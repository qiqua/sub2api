package service

import "context"

// WSAccountForReentry reloads the account already bound to a socket. A turn
// must reconnect if the account no longer belongs to its scheduling group.
func (s *OpenAIGatewayService) WSAccountForReentry(ctx context.Context, groupID *int64, accountID int64) *Account {
	if s == nil || s.accountRepo == nil {
		return nil
	}
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil || account == nil || account.ID != accountID || !s.openAIAccountMatchesSchedulingGroup(account, groupID) {
		return nil
	}
	return account
}
