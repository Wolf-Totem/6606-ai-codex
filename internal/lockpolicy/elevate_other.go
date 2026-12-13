//go:build !windows && !darwin

package lockpolicy

func RunElevatedApply(planPath string) error {
	return ExecuteSystemApplyPlan(planPath)
}

func RunElevatedUnlock() error {
	return ExecuteSystemUnlock()
}

func grantCatalogWritePermission(catalogPath, ownerUser string) error {
	return nil
}
