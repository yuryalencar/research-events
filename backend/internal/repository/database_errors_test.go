package repository_test

// When the database cannot be reached, every repository method must return the error
// instead of swallowing it. A cancelled context is the simplest way to make every
// query fail: GORM hands the context to the driver, which refuses to run anything.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"

	"github.com/yuryalencar/research-events/internal/model"
	"github.com/yuryalencar/research-events/internal/repository"
)

func TestRepositories_ReturnTheDatabaseErrorWhenTheContextIsCancelled(t *testing.T) {
	tx, rollback := beginTx(t)
	defer rollback()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	events := repository.NewEventRepository(tx)
	topics := repository.NewTopicRepository(tx)
	users := repository.NewUserRepository(tx)
	audits := repository.NewAuditRepository(tx)

	event := model.Event{Model: gorm.Model{ID: 1}, Slug: "x", Topics: []model.Topic{{Slug: "software-engineering"}}}
	deadline := model.Deadline{Model: gorm.Model{ID: 1}, EventID: 1}
	submitter := model.User{Name: "S", Email: "s@example.org"}
	audit := model.AuditLog{EntityType: model.AuditEntityEvent, EntityID: 1, Action: model.AuditActionUpdated, ChangedByID: 1}
	auditTopic := func(model.Topic) (model.AuditLog, error) { return audit, nil }
	auditTopicDiff := func(_, _ model.Topic) (model.AuditLog, error) { return audit, nil }

	calls := map[string]func() error{
		"events.FindActiveBySlug": func() error { _, err := events.FindActiveBySlug(ctx, "x"); return err },
		"events.Submit":           func() error { _, err := events.Submit(ctx, event, nil, submitter); return err },
		"events.ListEvents":       func() error { _, _, err := events.ListEvents(ctx, repository.ListEventsFilter{Page: 1, PageSize: 10}); return err },
		"events.FindByID":         func() error { _, err := events.FindByID(ctx, 1); return err },
		"events.FindDeadlineByID": func() error { _, err := events.FindDeadlineByID(ctx, 1, 1); return err },
		"events.AddDeadlines": func() error {
			_, err := events.AddDeadlines(ctx, event, []model.Deadline{deadline}, submitter, model.AuditActionDeadlineAdded)
			return err
		},
		"events.CancelDeadline":    func() error { _, err := events.CancelDeadline(ctx, event, deadline, submitter); return err },
		"events.SupersedeDeadline": func() error { _, err := events.SupersedeDeadline(ctx, event, deadline, deadline, submitter); return err },
		"events.Review":            func() error { _, err := events.Review(ctx, event, audit); return err },
		"topics.List":              func() error { _, err := topics.List(ctx); return err },
		"topics.ListAll":           func() error { _, err := topics.ListAll(ctx); return err },
		"topics.FindByID":          func() error { _, err := topics.FindByID(ctx, 1); return err },
		"topics.Create":            func() error { _, err := topics.Create(ctx, model.Topic{Name: "N", Slug: "n"}, auditTopic); return err },
		"topics.Rename":            func() error { _, err := topics.Rename(ctx, 1, "N", auditTopicDiff); return err },
		"topics.Retire":            func() error { _, err := topics.Retire(ctx, 1, time.Now(), auditTopic); return err },
		"users.FindByEmail":        func() error { _, err := users.FindByEmail(ctx, "a@b.c"); return err },
		"users.FindByID":           func() error { _, err := users.FindByID(ctx, 1); return err },
		"users.ExistsByEmail":      func() error { _, err := users.ExistsByEmail(ctx, "a@b.c"); return err },
		"users.Create":             func() error { _, err := users.Create(ctx, submitter); return err },
		"users.List":               func() error { _, _, err := users.List(ctx, repository.ListUsersFilter{Page: 1, PageSize: 10}); return err },
		"users.UpdateRole":         func() error { return users.UpdateRole(ctx, 1, model.UserRoleAdmin) },
		"users.UpdateTokens":       func() error { return users.UpdateTokens(ctx, 1, "j", time.Now(), "h", time.Now()) },
		"users.ClearTokens":        func() error { return users.ClearTokens(ctx, 1) },
		"users.IncrementFailed":    func() error { return users.IncrementFailedAttempts(ctx, 1) },
		"users.LockAccount":        func() error { return users.LockAccount(ctx, 1) },
		"users.ResetFailed":        func() error { return users.ResetFailedAttempts(ctx, 1) },
		"users.Unlock":             func() error { return users.Unlock(ctx, 1) },
		"users.UpdatePassword":     func() error { return users.UpdatePassword(ctx, 1, "hash") },
		"audits.Create":            func() error { return audits.Create(ctx, audit) },
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, call())
		})
	}
}
