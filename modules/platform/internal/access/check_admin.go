package access

import "system1/platform/internal/apperr"

func (c *Checker) CheckAdmin(user User) error {
	if !user.CanUseAdminOperations() {
		return apperr.Forbidden("admin only")
	}
	return nil
}
