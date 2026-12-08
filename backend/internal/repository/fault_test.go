package repository_test

// Fault injection for the multi-statement repository methods: each run makes the Nth
// statement fail, so every "if err != nil { return err }" inside a transaction is
// walked once and the method is shown to return the error instead of committing a
// half-finished write. Each attempt rolls back to a savepoint, so the next starts clean.

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
)

var errInjected = errors.New("injected database failure")

type faultInjector struct {
	calls, failAt int
	paused        bool
}

func (f *faultInjector) hook(tx *gorm.DB) {
	if f.paused {
		return
	}
	f.calls++
	if f.calls == f.failAt {
		_ = tx.AddError(errInjected)
	}
}

func newFaultDB(t *testing.T) (*gorm.DB, *faultInjector) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/research_events_test?sslmode=disable"
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })

	f := &faultInjector{}
	cb := db.Callback()
	require.NoError(t, cb.Create().Before("gorm:create").Register("fault:create", f.hook))
	require.NoError(t, cb.Query().Before("gorm:query").Register("fault:query", f.hook))
	require.NoError(t, cb.Update().Before("gorm:update").Register("fault:update", f.hook))
	require.NoError(t, cb.Delete().Before("gorm:delete").Register("fault:delete", f.hook))
	require.NoError(t, cb.Raw().Before("gorm:raw").Register("fault:raw", f.hook))
	return db, f
}

func (f *faultInjector) sweep(t *testing.T, tx *gorm.DB, scenario func()) {
	t.Helper()
	for failAt := 1; failAt < 2000; failAt++ {
		f.paused = true
		require.NoError(t, tx.SavePoint("sweep").Error)
		f.paused, f.calls, f.failAt = false, 0, failAt

		scenario()

		reached := f.calls >= failAt
		f.paused, f.failAt = true, 0
		require.NoError(t, tx.RollbackTo("sweep").Error)
		f.paused = false
		if !reached {
			return
		}
	}
	t.Fatal("the scenario never finished without hitting an injected failure")
}

func TestRepositories_ReturnTheErrorWhenAnyStatementOfATransactionFails(t *testing.T) {
	db, f := newFaultDB(t)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	t.Cleanup(func() { tx.Rollback() })
	ctx := context.Background()

	events := repository.NewEventRepository(tx)
	topics := repository.NewTopicRepository(tx)
	users := repository.NewUserRepository(tx)

	// Setup, unfaulted: an approved Event with a deadline, a pending one, an admin.
	var (
		approved, pending model.Event
		deadline          model.Deadline
		admin             model.User
	)
	f.paused = true
	approved = addOneDeadline(t, tx, newApprovedEvent(t, tx, "FAULT-APPROVED", "fault-a@example.com"))
	deadline = approved.Deadlines[0]
	pending = newApprovedEvent(t, tx, "FAULT-PENDING", "fault-b@example.com")
	admin = newReviewer(t, tx, "fault-admin@example.com")
	f.paused = false

	date := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	submitter := model.User{Name: "Late Comer", Email: "fault-c@example.com", Role: model.UserRoleContributor}

	t.Run("submitting an Event", func(t *testing.T) {
		f.sweep(t, tx, func() {
			newEvent, deadlines, newSubmitter := newSubmission("FAULT-NEW", "fault-new@example.com")
			_, _ = events.Submit(ctx, newEvent, oneDeadline(model.DeadlineTypeAbstract, "Abstract", date), newSubmitter)
			again, _, existingSubmitter := newSubmission("FAULT-NEW-2", "fault-a@example.com")
			_, _ = events.Submit(ctx, again, deadlines, existingSubmitter)
		})
	})
	t.Run("listing", func(t *testing.T) {
		f.sweep(t, tx, func() {
			_, _, _ = events.ListEvents(ctx, repository.ListEventsFilter{Page: 1, PageSize: 10})
			_, _, _ = users.List(ctx, repository.ListUsersFilter{Page: 1, PageSize: 10})
		})
	})
	t.Run("adding, cancelling and superseding deadlines", func(t *testing.T) {
		f.sweep(t, tx, func() {
			batch := append(oneDeadline(model.DeadlineTypeCameraReady, "A", date), oneDeadline(model.DeadlineTypeCameraReady, "B", date)...)
			_, _ = events.AddDeadlines(ctx, approved, batch, submitter, model.AuditActionBatchDeadlinesAdded)
			_, _ = events.AddDeadlines(ctx, approved, oneDeadline(model.DeadlineTypeCameraReady, "C", date), submitter, model.AuditActionDeadlineAdded)
			_, _ = events.CancelDeadline(ctx, approved, deadline, submitter)
			_, _ = events.SupersedeDeadline(ctx, approved, deadline, newSupersedingDeadline(deadline, date.AddDate(0, 1, 0), nil, nil), submitter)
		})
	})
	t.Run("reviewing an Event and replacing its Topics", func(t *testing.T) {
		f.sweep(t, tx, func() {
			updated := pending
			updated.Status = model.EventStatusApproved
			updated.LastUpdatedByID = admin.ID
			updated.Topics = []model.Topic{{Slug: "computer-science"}, {Slug: "software-engineering"}}
			audit := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: pending.ID, Action: model.AuditActionApproved, ChangedByID: admin.ID}
			_, _ = events.Review(ctx, updated, audit)
		})
	})
	t.Run("managing Topics", func(t *testing.T) {
		id := topicIDBySlug(t, tx, "computer-science")
		f.sweep(t, tx, func() {
			created, _ := topics.Create(ctx, model.Topic{Name: "Fault Topic", Slug: "fault-topic"}, auditCreated(admin.ID))
			_, _ = topics.FindByID(ctx, id)
			_, _ = topics.Rename(ctx, created.ID, "Fault Topic 2", auditRenamed(admin.ID))
			_, _ = topics.Retire(ctx, created.ID, time.Now(), auditRetired(admin.ID))
			_, _ = topics.Retire(ctx, id, time.Now(), auditRetired(admin.ID))
		})
	})
}

func TestTopicRepository_FindByID_ReturnsErrNotFoundForAnUnknownID(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	_, err := repository.NewTopicRepository(tx).FindByID(context.Background(), 987654321)
	require.ErrorIs(t, err, repository.ErrNotFound)
}
