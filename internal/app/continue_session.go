package app

import (
	"context"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/session/catalog"
)

func selectContinueThread(
	ctx context.Context,
	paths dataPaths,
	repository *session.Repository,
	applicationConfig config.Config,
	wire string,
	creationCWD string,
) (id domain.ThreadID, resultErr error) {
	normalizedCWD, err := session.NormalizeCreationCWD(creationCWD)
	if err != nil {
		return "", fault.New(fault.CodeSessionCatalog, "session catalog selector is invalid")
	}
	instance, err := catalog.New(catalog.Config{
		SnapshotPath: paths.catalogPath,
	})
	if err != nil {
		return "", fault.New(fault.CodeSessionCatalog, "session catalog configuration is invalid")
	}
	if err := instance.Open(ctx); err != nil {
		return "", fault.New(fault.CodeSessionCatalog, "session catalog is unavailable")
	}
	defer func() {
		if instance.Close() != nil {
			id = ""
			resultErr = withCleanup(resultErr, fault.New(fault.CodeSessionCatalog, "close session catalog failed"))
		}
	}()
	report, err := instance.Reconcile(ctx, repository)
	if err != nil {
		return "", fault.New(fault.CodeSessionCatalog, "session catalog reconciliation failed")
	}
	if report.BusyUnindexed {
		return "", fault.New(fault.CodeSessionBusy, "session catalog contains an active unindexed thread")
	}
	entry, found, err := instance.LatestCompatible(ctx, catalog.Selector{
		CreationCWD: normalizedCWD, ProviderFamily: applicationConfig.Provider.Family,
		ProviderWire: wire, Model: applicationConfig.Provider.Model, ServiceID: applicationConfig.Provider.ServiceID(),
	})
	if err != nil {
		return "", fault.New(fault.CodeSessionCatalog, "session catalog query failed")
	}
	if !found {
		return "", fault.New(fault.CodeSessionNotFound, "compatible session thread was not found")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return entry.ThreadID, nil
}
