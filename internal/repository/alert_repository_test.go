package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
)

func createTestProperty(t *testing.T, producerRepo *repository.ProducerRepository, propertyRepo *repository.PropertyRepository) model.Property {
	t.Helper()
	producer := createTestProducer(t, producerRepo)
	property, err := propertyRepo.Create(context.Background(), model.Property{
		ProducerID: producer.ID,
		Latitude:   -22.9,
		Longitude:  -47.06,
		Crop:       "Milho",
		SoilType:   "Argiloso",
		CropStage:  model.CropStageFlowering,
	})
	if err != nil {
		t.Fatalf("create test property: %v", err)
	}
	return property
}

func TestAlertRepository_CreateAndListByProperty(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)

	start := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)

	created, err := alerts.Create(ctx, model.Alert{
		PropertyID:  property.ID,
		Level:       "critical",
		AlertType:   "frost",
		PeriodStart: start,
		PeriodEnd:   end,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected generated ID")
	}
	if created.TriggeredAt.IsZero() {
		t.Fatal("expected TriggeredAt to be set")
	}
	if created.ResolvedAt != nil {
		t.Fatal("expected ResolvedAt to be nil for new alert")
	}

	list, err := alerts.ListByProperty(ctx, property.ID)
	if err != nil {
		t.Fatalf("ListByProperty: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(list))
	}
	if list[0].AlertType != "frost" {
		t.Errorf("expected AlertType frost, got %q", list[0].AlertType)
	}
	if list[0].Level != "critical" {
		t.Errorf("expected Level critical, got %q", list[0].Level)
	}
}

func TestAlertRepository_ListByProperty_EmptyWhenNone(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)

	list, err := alerts.ListByProperty(ctx, property.ID)
	if err != nil {
		t.Fatalf("ListByProperty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 alerts, got %d", len(list))
	}
}

func TestAlertRepository_ListRecent_OrdersByTriggeredAtDesc(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)

	start := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		_, err := alerts.Create(ctx, model.Alert{
			PropertyID:  property.ID,
			Level:       "medium",
			AlertType:   "heavy_rain",
			PeriodStart: start,
			PeriodEnd:   start.Add(24 * time.Hour),
		})
		if err != nil {
			t.Fatalf("create alert %d: %v", i, err)
		}
	}

	recent, err := alerts.ListRecent(ctx, 2)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if len(recent) != 2 {
		t.Fatalf("expected 2 alerts (limit), got %d", len(recent))
	}
}

func TestAlertRepository_HasActiveAlert_TrueWhenUnresolved(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)
	start := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

	_, err := alerts.Create(ctx, model.Alert{
		PropertyID:  property.ID,
		Level:       "critical",
		AlertType:   "frost",
		PeriodStart: start,
		PeriodEnd:   start.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	active, err := alerts.HasActiveAlert(ctx, property.ID, "frost")
	if err != nil {
		t.Fatalf("HasActiveAlert: %v", err)
	}
	if !active {
		t.Error("expected HasActiveAlert to return true for an unresolved alert")
	}
}

func TestAlertRepository_HasActiveAlert_FalseWhenNoneExists(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)

	active, err := alerts.HasActiveAlert(ctx, property.ID, "frost")
	if err != nil {
		t.Fatalf("HasActiveAlert: %v", err)
	}
	if active {
		t.Error("expected HasActiveAlert to return false when no alert exists")
	}
}

func TestAlertRepository_HasActiveAlert_FalseForDifferentAlertType(t *testing.T) {
	pool := testPool(t)
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)
	ctx := context.Background()

	property := createTestProperty(t, producers, properties)
	start := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

	_, err := alerts.Create(ctx, model.Alert{
		PropertyID:  property.ID,
		Level:       "medium",
		AlertType:   "heavy_rain",
		PeriodStart: start,
		PeriodEnd:   start.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	active, err := alerts.HasActiveAlert(ctx, property.ID, "frost")
	if err != nil {
		t.Fatalf("HasActiveAlert: %v", err)
	}
	if active {
		t.Error("expected HasActiveAlert to return false for a different alert type")
	}
}

// seedRealAndDemoAlerts creates one real "frost" alert and one demo
// "heat_wave" alert on the same property.
func seedRealAndDemoAlerts(t *testing.T, pool *pgxpool.Pool) (property model.Property, realAlert, demoAlert model.Alert) {
	t.Helper()
	ctx := context.Background()
	producers := repository.NewProducerRepository(pool)
	properties := repository.NewPropertyRepository(pool)
	alerts := repository.NewAlertRepository(pool)

	property = createTestProperty(t, producers, properties)
	start := time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC)

	var err error
	realAlert, err = alerts.Create(ctx, model.Alert{
		PropertyID: property.ID, Level: "critical", AlertType: "frost",
		PeriodStart: start, PeriodEnd: start.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create real alert: %v", err)
	}
	demoAlert, err = alerts.Create(ctx, model.Alert{
		PropertyID: property.ID, Level: "critical", AlertType: "heat_wave",
		PeriodStart: start, PeriodEnd: start.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create demo alert: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE alerts SET is_demo = true WHERE id = $1`, demoAlert.ID); err != nil {
		t.Fatalf("mark demo alert: %v", err)
	}
	return property, realAlert, demoAlert
}

func resolvedByID(t *testing.T, alerts *repository.AlertRepository, propertyID string) map[string]bool {
	t.Helper()
	list, err := alerts.ListByProperty(context.Background(), propertyID)
	if err != nil {
		t.Fatalf("ListByProperty: %v", err)
	}
	out := make(map[string]bool, len(list))
	for _, a := range list {
		out[a.ID] = a.ResolvedAt != nil
	}
	return out
}

func TestAlertRepository_ResolveInactive_NoActiveTypes_KeepsDemoAlerts(t *testing.T) {
	pool := testPool(t)
	alerts := repository.NewAlertRepository(pool)
	property, realAlert, demoAlert := seedRealAndDemoAlerts(t, pool)

	if err := alerts.ResolveInactiveForProperty(context.Background(), property.ID, nil); err != nil {
		t.Fatalf("ResolveInactiveForProperty: %v", err)
	}

	resolved := resolvedByID(t, alerts, property.ID)
	if !resolved[realAlert.ID] {
		t.Error("expected the real alert to be resolved")
	}
	if resolved[demoAlert.ID] {
		t.Error("the scan must not resolve a demo alert")
	}
}

func TestAlertRepository_ResolveInactive_WithActiveTypes_KeepsDemoAlerts(t *testing.T) {
	pool := testPool(t)
	alerts := repository.NewAlertRepository(pool)
	property, realAlert, demoAlert := seedRealAndDemoAlerts(t, pool)

	// "heavy_rain" is the only type still detected, so both "frost" (real)
	// and "heat_wave" (demo) look inactive to the scan.
	if err := alerts.ResolveInactiveForProperty(context.Background(), property.ID, []string{"heavy_rain"}); err != nil {
		t.Fatalf("ResolveInactiveForProperty: %v", err)
	}

	resolved := resolvedByID(t, alerts, property.ID)
	if !resolved[realAlert.ID] {
		t.Error("expected the real alert to be resolved")
	}
	if resolved[demoAlert.ID] {
		t.Error("the scan must not resolve a demo alert")
	}
}
