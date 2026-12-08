package importer

import (
	"errors"
	"strings"
)

// ErrPermissionNotRecorded is returned when a production apply is attempted
// before the upstream maintainers' written permission has been recorded.
var ErrPermissionNotRecorded = errors.New(
	"production import refused: the upstream maintainers' written permission is not recorded " +
		"(set IMPORT_PERMISSION_REF to a link or note that proves it; see docs/operations/importer.md)")

// CheckApplyAllowed is the release gate for the first production import.
// se-deadlines declares no license, so redistributing its data needs written
// permission. Only a production apply is gated: dry runs write no Event data,
// and development runs use local or fixture data.
//
// permissionRef is a pointer to the recorded permission (an issue or email
// link), not the permission itself; an empty value means "not recorded".
func CheckApplyAllowed(env string, mode Mode, permissionRef string) error {
	if mode != ModeApply || !strings.EqualFold(strings.TrimSpace(env), "production") {
		return nil
	}
	if strings.TrimSpace(permissionRef) == "" {
		return ErrPermissionNotRecorded
	}
	return nil
}
