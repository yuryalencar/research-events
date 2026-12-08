package importer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yuryalencar/research-events/internal/importer"
)

// The production gate: applying in production needs the upstream maintainers'
// written permission to be recorded. Everything else stays unblocked.
func TestCheckApplyAllowed(t *testing.T) {
	t.Run("refuses a production apply while no permission is recorded", func(t *testing.T) {
		err := importer.CheckApplyAllowed("production", importer.ModeApply, "")
		require.Error(t, err)
		assert.ErrorIs(t, err, importer.ErrPermissionNotRecorded)
	})

	t.Run("treats a blank permission reference as not recorded", func(t *testing.T) {
		err := importer.CheckApplyAllowed("production", importer.ModeApply, "   ")
		assert.ErrorIs(t, err, importer.ErrPermissionNotRecorded)
	})

	t.Run("allows a production apply once permission is recorded", func(t *testing.T) {
		assert.NoError(t, importer.CheckApplyAllowed("production", importer.ModeApply, "https://github.com/se-deadlines/x/issues/1#permission"))
	})

	t.Run("never blocks a production dry run", func(t *testing.T) {
		assert.NoError(t, importer.CheckApplyAllowed("production", importer.ModeDryRun, ""))
	})

	t.Run("never blocks development applies", func(t *testing.T) {
		assert.NoError(t, importer.CheckApplyAllowed("development", importer.ModeApply, ""))
		assert.NoError(t, importer.CheckApplyAllowed("", importer.ModeApply, ""))
	})

	t.Run("is case-insensitive about the environment name", func(t *testing.T) {
		assert.ErrorIs(t, importer.CheckApplyAllowed(" Production ", importer.ModeApply, ""), importer.ErrPermissionNotRecorded)
	})
}
