package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Keep a digest so that a retry of an already imported file still matches after an
// operator renames the account or a refresh rotates the original credentials.
func importIdentity(a *service.Account) string {
	get := func(key string) string { return strings.TrimSpace(a.GetCredential(key)) }
	workspace, user := get("chatgpt_account_id"), get("chatgpt_user_id")
	access, refresh := get("access_token"), get("refresh_token")
	var identity []string
	switch {
	case a.IsOpenAIAgentIdentity() && workspace != "":
		identity = []string{"agent_workspace", workspace}
	case a.Platform == service.PlatformOpenAI && access != "" && refresh == "":
		identity = []string{"access", access}
	case workspace != "":
		identity = []string{"workspace", workspace, user}
	case user != "":
		identity = []string{"user", user}
	case get("account_id") != "":
		identity = []string{"account", get("account_id"), get("organization_id"), get("project_id")}
	case get("email") != "":
		identity = []string{"email", strings.ToLower(get("email")), get("organization_id"), get("project_id")}
	case refresh != "":
		identity = []string{"refresh", refresh}
	case access != "":
		identity = []string{"access", access}
	default:
		identity = []string{"metadata", strings.TrimSpace(a.Name)}
	}
	data, _ := json.Marshal(identity)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func existingImport(ctx context.Context, tx *sql.Tx, a *service.Account, digest string) (*service.Account, error) {
	// Legacy accounts lack a digest. Narrow candidates before decoding any credentials.
	rows, err := tx.QueryContext(ctx, `SELECT id, name, credentials, schedulable,
		COALESCE(extra->>'oauth_import_identity',''), COALESCE(extra->>'oauth_import_pause_reason','')
		FROM accounts WHERE deleted_at IS NULL AND parent_account_id IS NULL AND platform=$1 AND type='oauth'
		AND (extra->>'oauth_import_identity'=$2 OR name=$3
		 OR (NULLIF($4,'') IS NOT NULL AND credentials->>'refresh_token'=$4)
		 OR (NULLIF($5,'') IS NOT NULL AND credentials->>'access_token'=$5)
		 OR (NULLIF($6,'') IS NOT NULL AND credentials->>'chatgpt_account_id'=$6)
		 OR (NULLIF($7,'') IS NOT NULL AND credentials->>'chatgpt_user_id'=$7)
		 OR (NULLIF($8,'') IS NOT NULL AND lower(credentials->>'email')=lower($8))
		 OR (NULLIF($9,'') IS NOT NULL AND credentials->>'account_id'=$9))
		ORDER BY id FOR SHARE`, a.Platform, digest, a.Name, a.GetCredential("refresh_token"), a.GetCredential("access_token"), a.GetCredential("chatgpt_account_id"), a.GetCredential("chatgpt_user_id"), a.GetCredential("email"), a.GetCredential("account_id"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		candidate := service.Account{Platform: a.Platform, Type: service.AccountTypeOAuth}
		var raw []byte
		var previous, reason string
		if err := rows.Scan(&candidate.ID, &candidate.Name, &raw, &candidate.Schedulable, &previous, &reason); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &candidate.Credentials); err != nil {
			return nil, err
		}
		if previous != digest && importIdentity(&candidate) != digest && !sameImportToken(a, &candidate) {
			continue
		}
		if reason != "" && !candidate.Schedulable {
			candidate.Extra = map[string]any{"oauth_import_pause_reason": reason}
		}
		return &candidate, nil
	}
	return nil, rows.Err()
}

func sameImportToken(a, b *service.Account) bool {
	for _, key := range []string{"chatgpt_account_id", "chatgpt_user_id", "account_id", "organization_id", "project_id"} {
		x, y := a.GetCredential(key), b.GetCredential(key)
		if x != "" && y != "" && x != y {
			return false
		}
	}
	for _, key := range []string{"refresh_token", "access_token"} {
		if token := a.GetCredential(key); token != "" && token == b.GetCredential(key) {
			return true
		}
	}
	return false
}

func (r *oauthImportConfigRepository) CreateImport(ctx context.Context, input *service.CreateAccountInput, source service.OAuthImportSource) (*service.Account, bool, error) {
	if err := service.CheckOAuthImportAccess(ctx); err != nil {
		return nil, false, err
	}
	if input == nil || input.Type != service.AccountTypeOAuth || !service.SupportsOAuthImportPolicy(input.Platform) || (source != service.OAuthImportJSON && source != service.OAuthImportTwoFA) {
		return nil, false, infraerrors.BadRequest("INVALID_OAUTH_IMPORT", "Invalid account type, platform or import source")
	}
	if err := service.ValidateOAuthImportMaterial(input.Credentials, input.Extra); err != nil {
		return nil, false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	// Imports can match on overlapping identities (e.g. rotated tokens in the same
	// workspace). Serialize this rare administrative write per platform, across replicas.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(260,hashtext($1))`, input.Platform); err != nil {
		return nil, false, err
	}
	identity := service.Account{Name: input.Name, Platform: input.Platform, Type: input.Type, Credentials: input.Credentials}
	digest := importIdentity(&identity)
	existing, err := existingImport(ctx, tx, &identity, digest)
	if err != nil || existing != nil {
		return existing, false, err
	}
	policy, err := loadOAuthImportPolicy(ctx, tx, input.Platform)
	if err != nil {
		return nil, false, err
	}
	a, err := service.PrepareOAuthImport(input, source, policy, time.Now())
	if err != nil {
		return nil, false, err
	}
	a.Extra["oauth_import_identity"] = digest
	a.Extra["oauth_import_source"] = string(source)
	if len(a.GroupIDs) == 0 && !input.SkipDefaultGroupBind {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM groups WHERE platform=$1 AND name=$2 AND status='active' AND deleted_at IS NULL FOR SHARE`, a.Platform, a.Platform+"-default").Scan(&id)
		if err == nil {
			a.GroupIDs = []int64{id}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
	}
	if err := validateOAuthImportGroups(ctx, tx, a.Platform, a.GroupIDs); err != nil {
		return nil, false, err
	}
	if len(a.GroupIDs) > 0 && !input.SkipMixedChannelCheck && (a.Platform == service.PlatformAnthropic || a.Platform == service.PlatformAntigravity) {
		var mixed bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account_groups ag JOIN accounts a ON a.id=ag.account_id WHERE ag.group_id=ANY($1) AND a.deleted_at IS NULL AND a.platform IN ('anthropic','antigravity') AND a.platform<>$2)`, pq.Array(a.GroupIDs), a.Platform).Scan(&mixed); err != nil {
			return nil, false, err
		}
		if mixed {
			return nil, false, infraerrors.BadRequest("OAUTH_IMPORT_MIXED_GROUP", "A selected group contains a different OAuth channel")
		}
	}
	credentialJSON, err := json.Marshal(normalizeJSONMap(a.Credentials))
	if err != nil {
		return nil, false, err
	}
	extraJSON, err := json.Marshal(a.Extra)
	if err != nil {
		return nil, false, err
	}
	// Omit rate_multiplier entirely when no override was supplied, so the normal
	// account default (including local billing customizations) remains authoritative.
	columns := `name,notes,platform,type,credentials,extra,proxy_id,concurrency,priority,load_factor,expires_at,auto_pause_on_expired,status,schedulable`
	values := `$1,$2,$3,$4,$5::jsonb,$6::jsonb,$7,$8,$9,$10,$11,$12,$13,$14`
	args := []any{a.Name, a.Notes, a.Platform, a.Type, string(credentialJSON), string(extraJSON), a.ProxyID, a.Concurrency, a.Priority, a.LoadFactor, a.ExpiresAt, a.AutoPauseOnExpired, a.Status, a.Schedulable}
	if a.RateMultiplier != nil {
		columns += ",rate_multiplier"
		values += ",$15"
		args = append(args, *a.RateMultiplier)
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO accounts (`+columns+`) VALUES (`+values+`) RETURNING id, created_at, updated_at, rate_multiplier`, args...).Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt, &a.RateMultiplier)
	if err != nil {
		return nil, false, err
	}
	if len(a.GroupIDs) > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority) SELECT $1, group_id, ord FROM unnest($2::bigint[]) WITH ORDINALITY AS g(group_id,ord)`, a.ID, pq.Array(a.GroupIDs))
		if err != nil {
			return nil, false, err
		}
	}
	if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, buildSchedulerGroupPayload(a.GroupIDs)); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return a, true, nil
}
