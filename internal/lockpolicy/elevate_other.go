//go:build !windows && !darwin

package lockpolicy

func RunElevatedApply(planPath string) error {
	return ExecuteSystemApplyPlan(planPath)
}

func RunElevatedUnlock() error {
	return ExecuteSystemUnlock()
}

func RunElevatedForceCleanSystemPolicy() error {
	return ExecuteForceCleanSystemPolicy()
}

func grantCatalogWritePermission(catalogPath, ownerUser string) error {
	return nil
}
