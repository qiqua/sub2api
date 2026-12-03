package service

// AccountOperationsRuntime connects probes to the constructed gateway before
// starting workers. The native test runner and credential recovery both depend
// on that gateway, so constructing it from the workers would create a cycle.
type AccountOperationsRuntime struct {
	excel   *ExcelAuthorizationService
	exits   *BPSExitPool
	reviews *OAuth429Service
}

func StartAccountOperations(gateway *OpenAIGatewayService, excel *ExcelAuthorizationService, exits *BPSExitPool, reviews *OAuth429Service, admin AdminService) *AccountOperationsRuntime {
	gateway.SetExcelBPS(excel, exits)
	gateway.SetOAuth429Service(reviews)
	excel.SetGroupBindingValidator(admin.ValidateAccountGroupBindings)
	excel.SetProbeExit(exits.WithAccountCheckExit)
	excel.SetProbe(gateway)
	exits.Start()
	excel.Start()
	reviews.Start()
	return &AccountOperationsRuntime{excel: excel, exits: exits, reviews: reviews}
}

func (r *AccountOperationsRuntime) Stop() {
	r.reviews.Stop()
	r.excel.Stop()
	r.exits.Stop()
}
