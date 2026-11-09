package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
)

// seedDemoTarget creates a user with one producer (with the given phone) and
// one property, and returns the user ID and the property.
func seedDemoTarget(t *testing.T, pool *pgxpool.Pool, email, phone string) (string, model.Property) {
	t.Helper()
	ctx := context.Background()
	userID := createTestUser(t, pool, email)

	producer, err := repository.NewProducerRepository(pool).CreateForUser(ctx, userID, model.Producer{
		Name: "Seu Zé", WhatsAppPhone: phone, City: "Recife", State: "PE",
	})
	if err != nil {
		t.Fatalf("create producer: %v", err)
	}
	property, err := repository.NewPropertyRepository(pool).CreateForUser(ctx, userID, model.Property{
		ProducerID: producer.ID, Latitude: -8.05, Longitude: -34.9,
		Crop: "Milho", SoilType: "Argiloso", CropStage: model.CropStageFlowering,
	})
	if err != nil {
		t.Fatalf("create property: %v", err)
	}
	return userID, property
}

func newDemoAlert(propertyID, alertType string) model.Alert {
	start := time.Now()
	return model.Alert{
		PropertyID: propertyID, Level: "critical", AlertType: alertType,
		PeriodStart: start, PeriodEnd: start.Add(48 * time.Hour),
	}
}

func newSentLog(t *testing.T, pool *pgxpool.Pool, alertID string, property model.Property) model.NotificationLog {
	t.Helper()
	propertyID := property.ID
	log, err := repository.NewNotificationRepository(pool).Create(context.Background(), model.NotificationLog{
		AlertID: &alertID, ProducerID: property.ProducerID, PropertyID: &propertyID,
		Phone: "5581999999999", Message: "msg", Status: model.NotificationStatusSent,
	})
	if err != nil {
		t.Fatalf("create log: %v", err)
	}
	return log
}

func TestDemoRepository_TargetForUser(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	ctx := context.Background()
	userA, propA := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")
	userB, _ := seedDemoTarget(t, pool, "b@exemplo.com", "5581977776666")

	got, err := repo.TargetForUser(ctx, propA.ID, userA)
	if err != nil {
		t.Fatalf("TargetForUser: %v", err)
	}
	if got.PropertyID != propA.ID || got.ProducerID != propA.ProducerID || got.Phone != "5581988887777" {
		t.Fatalf("unexpected target: %+v", got)
	}

	if _, err := repo.TargetForUser(ctx, propA.ID, userB); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("another user's property: want ErrNotFound, got %v", err)
	}
	if _, err := repo.TargetForUser(ctx, "not-a-uuid", userA); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("malformed id: want ErrNotFound, got %v", err)
	}
}

func TestDemoRepository_CreateAlert_MarksDemo(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	ctx := context.Background()
	_, prop := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")

	created, err := repo.CreateAlert(ctx, newDemoAlert(prop.ID, "frost"))
	if err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}
	if created.ID == "" || created.ResolvedAt != nil {
		t.Fatalf("unexpected alert: %+v", created)
	}

	var isDemo bool
	if err := pool.QueryRow(ctx, `SELECT is_demo FROM alerts WHERE id = $1`, created.ID).Scan(&isDemo); err != nil {
		t.Fatalf("read is_demo: %v", err)
	}
	if !isDemo {
		t.Fatal("expected is_demo = true")
	}
}

func TestDemoRepository_AdvanceLogForUser_WalksSentDeliveredRead(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	ctx := context.Background()
	userA, prop := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")
	userB, _ := seedDemoTarget(t, pool, "b@exemplo.com", "5581977776666")

	alert, err := repo.CreateAlert(ctx, newDemoAlert(prop.ID, "frost"))
	if err != nil {
		t.Fatalf("CreateAlert: %v", err)
	}
	log := newSentLog(t, pool, alert.ID, prop)

	if _, err := repo.AdvanceLogForUser(ctx, log.ID, userB); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("another user's log: want ErrNotFound, got %v", err)
	}

	step1, err := repo.AdvanceLogForUser(ctx, log.ID, userA)
	if err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if step1.Status != model.NotificationStatusDelivered || step1.DeliveredAt == nil || step1.ReadAt != nil {
		t.Fatalf("after first advance want delivered with delivered_at only, got %+v", step1)
	}

	step2, err := repo.AdvanceLogForUser(ctx, log.ID, userA)
	if err != nil {
		t.Fatalf("second advance: %v", err)
	}
	if step2.Status != model.NotificationStatusRead || step2.ReadAt == nil || step2.DeliveredAt == nil {
		t.Fatalf("after second advance want read with both timestamps, got %+v", step2)
	}

	if _, err := repo.AdvanceLogForUser(ctx, log.ID, userA); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("advancing a read log: want ErrNotFound, got %v", err)
	}
}

func TestDemoRepository_AdvanceLogForUser_IgnoresLogsOfRealAlerts(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	ctx := context.Background()
	userA, prop := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")

	realAlert, err := repository.NewAlertRepository(pool).Create(ctx, newDemoAlert(prop.ID, "frost"))
	if err != nil {
		t.Fatalf("create real alert: %v", err)
	}
	log := newSentLog(t, pool, realAlert.ID, prop)

	if _, err := repo.AdvanceLogForUser(ctx, log.ID, userA); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("log of a real alert: want ErrNotFound, got %v", err)
	}
}

func TestDemoRepository_ResolveForUser_OnlyOwnOpenDemoAlerts(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()
	userA, propA := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")
	_, propB := seedDemoTarget(t, pool, "b@exemplo.com", "5581977776666")

	mine, err := repo.CreateAlert(ctx, newDemoAlert(propA.ID, "frost"))
	if err != nil {
		t.Fatalf("CreateAlert mine: %v", err)
	}
	theirs, err := repo.CreateAlert(ctx, newDemoAlert(propB.ID, "frost"))
	if err != nil {
		t.Fatalf("CreateAlert theirs: %v", err)
	}
	realAlert, err := alerts.Create(ctx, newDemoAlert(propA.ID, "heat_wave"))
	if err != nil {
		t.Fatalf("create real: %v", err)
	}

	n, err := repo.ResolveForUser(ctx, userA)
	if err != nil {
		t.Fatalf("ResolveForUser: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 resolved, got %d", n)
	}

	if !resolvedByID(t, alerts, propA.ID)[mine.ID] {
		t.Error("own demo alert should be resolved")
	}
	if resolvedByID(t, alerts, propA.ID)[realAlert.ID] {
		t.Error("real alert must stay open")
	}
	if resolvedByID(t, alerts, propB.ID)[theirs.ID] {
		t.Error("another user's demo alert must stay open")
	}

	again, err := repo.ResolveForUser(ctx, userA)
	if err != nil || again != 0 {
		t.Fatalf("second resolve: want 0, nil; got %d, %v", again, err)
	}
}

func TestDemoRepository_ClearForUser_RemovesOnlyOwnDemoAlertsAndLogs(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewDemoRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()
	userA, propA := seedDemoTarget(t, pool, "a@exemplo.com", "5581988887777")
	_, propB := seedDemoTarget(t, pool, "b@exemplo.com", "5581977776666")

	demoA, _ := repo.CreateAlert(ctx, newDemoAlert(propA.ID, "frost"))
	demoLog := newSentLog(t, pool, demoA.ID, propA)
	demoB, _ := repo.CreateAlert(ctx, newDemoAlert(propB.ID, "frost"))
	realA, err := alerts.Create(ctx, newDemoAlert(propA.ID, "heat_wave"))
	if err != nil {
		t.Fatalf("create real: %v", err)
	}
	realLog := newSentLog(t, pool, realA.ID, propA)

	n, err := repo.ClearForUser(ctx, userA)
	if err != nil {
		t.Fatalf("ClearForUser: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 alert deleted, got %d", n)
	}

	count := func(query string, args ...any) int {
		var c int
		if err := pool.QueryRow(ctx, query, args...).Scan(&c); err != nil {
			t.Fatalf("count: %v", err)
		}
		return c
	}
	if count(`SELECT count(*) FROM alerts WHERE id = $1`, demoA.ID) != 0 {
		t.Error("own demo alert should be gone")
	}
	if count(`SELECT count(*) FROM notification_logs WHERE id = $1`, demoLog.ID) != 0 {
		t.Error("log of the own demo alert should be gone")
	}
	if count(`SELECT count(*) FROM alerts WHERE id = $1`, realA.ID) != 1 {
		t.Error("real alert must survive")
	}
	if count(`SELECT count(*) FROM notification_logs WHERE id = $1`, realLog.ID) != 1 {
		t.Error("log of a real alert must survive")
	}
	if count(`SELECT count(*) FROM alerts WHERE id = $1`, demoB.ID) != 1 {
		t.Error("another user's demo alert must survive")
	}
}
