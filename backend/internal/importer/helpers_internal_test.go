package importer

// Small unexported helpers whose edge cases no run can reach on purpose.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
)

func TestParsePrecision_UnknownNameFallsBackToUnknown(t *testing.T) {
	assert.Equal(t, PrecisionUnknown, parsePrecision("galactic"))
	assert.Equal(t, PrecisionCity, parsePrecision("city"))
}

func TestBaseSlug_FallsBackWhenTheNameHasNoLettersOrDigits(t *testing.T) {
	assert.Equal(t, "event-2026", baseSlug("!!!", 2026))
}

func TestDeref_NilPointerIsEmpty(t *testing.T) {
	s := "x"
	assert.Equal(t, "", deref(nil))
	assert.Equal(t, "x", deref(&s))
}

func TestMonthOf_RejectsNamesShorterThanThreeLetters(t *testing.T) {
	_, ok := monthOf("Ap")
	assert.False(t, ok)
}

func TestPreferLive_FallsBackToTheFirstRowWhenEveryRowWasRemoved(t *testing.T) {
	rows := []model.Event{
		{Status: model.EventStatusRejected, Name: "first"},
		{Status: model.EventStatusRejected, Name: "second"},
	}
	assert.Equal(t, "first", preferLive(rows).Name)
	assert.Nil(t, firstOf(nil))
}

func TestReadDataFiles_ReportsAMissingFile(t *testing.T) {
	_, err := readDataFiles(t.TempDir(), []string{"nope.yml"}, 1024)
	require.ErrorContains(t, err, "nope.yml")
}

func TestReadDataFiles_ReportsAFileItCannotOpen(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can open any file")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "locked.yml")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o000))
	_, err := readDataFiles(dir, []string{"locked.yml"}, 1024)
	require.ErrorContains(t, err, "open")
}

func TestHoldsActive_IgnoresRejectedAndRemovedEvents(t *testing.T) {
	assert.False(t, holdsActive([]model.Event{{Status: model.EventStatusRejected}, {Model: gorm.Model{DeletedAt: gorm.DeletedAt{Valid: true}}}}))
}
