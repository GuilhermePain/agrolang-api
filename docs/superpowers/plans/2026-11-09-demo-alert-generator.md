# Gerador de alertas para o pitch — Plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Página `/demo` (logado) que gera alertas sob demanda — in-app, log + mockup de WhatsApp, e um gancho para push — para a apresentação, com o app do produtor atualizando sozinho em uma segunda tela.

**Architecture:** Endpoints `/demo/*` na API Go, escopados ao dono, gravam nas mesmas tabelas do fluxo real (`alerts` com `is_demo = true`, `notification_logs` com a mensagem real do `notifier.BuildMessage`). A página Next chama server actions que falam com esses endpoints. Dashboard e `/notifications` ganham um `AutoRefresh` (polling de 5 s). O push entra por uma interface `push.Sender` com implementação noop (fase 2 troca por push real).

**Tech Stack:** Go 1.22 (net/http, pgx v5, migrate), Postgres/PostGIS, Next 16.3 (App Router, server actions, `proxy.ts`), React 19, Tailwind 4, Vitest.

**Spec:** `docs/superpowers/specs/2026-11-09-demo-alert-generator-design.md`

**Desvio do spec (decidido no plano):** adiciona `POST /demo/resolve` para o preset "Voltar ao normal" (resolve os alertas de demo sem apagá-los, assim o app mostra o selo "Resolvido"). "Limpar" continua sendo o `DELETE /demo/alerts`. A Task 1 atualiza o spec.

## Regras do ambiente (leia antes de começar)

- Trabalhe **somente** neste worktree: `/home/lukas-melo/PROJETOS/agrolang/.claude/worktrees/demo-alert-generator` (branch `worktree-demo-alert-generator`). Não toque no checkout principal: a outra sessão (PWA) tem mudanças não commitadas lá.
- **Nunca** rode `go test` contra o banco de dev: os testes de repository dão `TRUNCATE`. Sempre exporte `TEST_DATABASE_URL` apontando para o banco `agrolang_test` criado na Task 0.
- `gofmt` no shell do usuário é alias de `gofmt -w .`. Use sempre `"$(go env GOROOT)/bin/gofmt" -l <arquivos>`. Não reformate `internal/service/risk/engine.go` nem `internal/model/notification_log.go`.
- A máquina tem ~7,6 GB de RAM: rode uma coisa pesada por vez (testes, `npm`, servidor, navegador) e encerre o que iniciou.
- A porta 8080 é de outro projeto. Rode a API local com `HTTP_PORT=8081`.
- O Next daqui é o 16.x (`proxy.ts`, `cookies()` assíncrono). Antes de escrever código web, leia o trecho relevante de `web/node_modules/next/dist/docs/` (`web/AGENTS.md`).
- Todo commit termina com a linha `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`.

## Estrutura de arquivos

| Arquivo | Ação | Responsabilidade |
|---|---|---|
| `migrations/000006_add_alerts_is_demo.{up,down}.sql` | criar | coluna `alerts.is_demo` |
| `internal/repository/alert_repository.go` | modificar | scan real não resolve alertas de demo |
| `internal/repository/demo_repository.go` | criar | SQL do gerador: alvo, criar alerta, avançar log, resolver, limpar |
| `internal/push/push.go` | criar | interface `Sender`, `ErrUnavailable`, `Noop` |
| `internal/handler/demo_handler.go` | criar | 4 rotas `/demo/*` |
| `cmd/api/main.go` | modificar | monta `DemoRepository` + `DemoHandler` e registra |
| `web/lib/demo.ts` | criar | tipos, presets e funções puras do gerador |
| `web/lib/api.ts` | modificar | chamadas `/demo/*` (server-only) |
| `web/app/actions/demo.ts` | criar | server actions do gerador |
| `web/components/AutoRefresh.tsx` | criar | `router.refresh()` a cada 5 s com aba visível |
| `web/components/demo/WhatsAppMock.tsx` | criar | mockup da conversa com ticks |
| `web/components/demo/DemoPanel.tsx` | criar | UI do gerador (client) |
| `web/app/demo/page.tsx` | criar | página `/demo` (server) |
| `web/app/page.tsx`, `web/app/notifications/page.tsx` | modificar | incluem `<AutoRefresh />` |

---

### Task 0: Preparação do ambiente de teste

**Files:** nenhum arquivo do repositório.

- [ ] **Step 1: Confirmar que o Postgres de dev está de pé**

Run: `docker ps --format '{{.Names}} {{.Status}}' | grep agrolang-db`
Expected: uma linha `agrolang-db-1 Up ...`. Se não aparecer, suba só o banco: `docker compose up -d db` (no worktree) e espere o healthcheck.

- [ ] **Step 2: Criar um banco de teste separado dentro do mesmo container**

Run:
```bash
docker exec agrolang-db-1 psql -U agrolang -d postgres -c "CREATE DATABASE agrolang_test"
```
Expected: `CREATE DATABASE`. Se responder `already exists`, siga em frente.

- [ ] **Step 3: Aplicar as migrations no banco de teste**

Run:
```bash
migrate -path migrations -database "postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" up
```
Expected: linhas `1/u ...` até `5/u ...`. (As migrations criam a extensão PostGIS; a imagem do container já a tem.)

- [ ] **Step 4: Baseline Go no banco de teste**

Run:
```bash
export TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable"
go test ./... 2>&1 | tail -20
```
Expected: todos os pacotes `ok`. Se algo falhar, pare e reporte antes de continuar (pode ser falha pré-existente).

- [ ] **Step 5: Instalar dependências web e baseline Vitest**

Run (um de cada vez, sem servidor rodando):
```bash
cd web && npm ci && npm test 2>&1 | tail -15
```
Expected: `Test Files ... passed`. Volte para a raiz do worktree depois (`cd ..`).

Não há commit nesta task.

---

### Task 1: Migration `is_demo` e scan que respeita alertas de demo

**Files:**
- Create: `migrations/000006_add_alerts_is_demo.up.sql`
- Create: `migrations/000006_add_alerts_is_demo.down.sql`
- Modify: `internal/repository/alert_repository.go` (`ResolveInactiveForProperty`)
- Modify: `internal/repository/alert_repository_test.go`
- Modify: `docs/superpowers/specs/2026-11-09-demo-alert-generator-design.md`

- [ ] **Step 1: Escrever os testes que falham**

Acrescente ao fim de `internal/repository/alert_repository_test.go`:

```go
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
```

Adicione `"github.com/jackc/pgx/v5/pgxpool"` aos imports do arquivo de teste.

- [ ] **Step 2: Rodar e ver falhar**

Run: `TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" go test ./internal/repository/ -run 'ResolveInactive' -v`
Expected: FAIL com `column "is_demo" of relation "alerts" does not exist` (o `UPDATE` do helper).

- [ ] **Step 3: Criar a migration**

`migrations/000006_add_alerts_is_demo.up.sql`:
```sql
-- Alerts fired by the pitch/demo generator. The real scan must never touch
-- them, and "clear demo alerts" must never touch real ones.
ALTER TABLE alerts ADD COLUMN is_demo BOOLEAN NOT NULL DEFAULT false;
```

`migrations/000006_add_alerts_is_demo.down.sql`:
```sql
ALTER TABLE alerts DROP COLUMN is_demo;
```

Aplique no banco de **teste**:
```bash
migrate -path migrations -database "postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" up
```
Expected: `6/u add_alerts_is_demo`.

- [ ] **Step 4: Fazer o scan ignorar alertas de demo**

Em `internal/repository/alert_repository.go`, em `ResolveInactiveForProperty`, troque as duas queries:

```go
	if len(activeAlertTypes) == 0 {
		query = `UPDATE alerts SET resolved_at = now() WHERE property_id = $1 AND resolved_at IS NULL AND is_demo = false`
		args = []any{propertyID}
	} else {
		query = `UPDATE alerts SET resolved_at = now() WHERE property_id = $1 AND resolved_at IS NULL AND is_demo = false AND alert_type != ALL($2)`
		args = []any{propertyID, activeAlertTypes}
	}
```

- [ ] **Step 5: Rodar e ver passar**

Run: `TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" go test ./internal/repository/ -run 'ResolveInactive|AlertRepository' -v 2>&1 | tail -20`
Expected: PASS.

- [ ] **Step 6: Atualizar o spec com a rota nova**

Em `docs/superpowers/specs/2026-11-09-demo-alert-generator-design.md`, na tabela da seção 3.2, acrescente a linha depois de `POST /demo/notifications/{id}/advance`:

```
| `POST /demo/resolve` | — | Resolve (`resolved_at = now()`) todos os alertas `is_demo` abertos do usuário. Usado pelo preset "Voltar ao normal". |
```

E na seção 3.4, troque `"Voltar ao normal" (resolve os alertas de demo)` por `"Voltar ao normal" (chama /demo/resolve)` se o texto existir; senão deixe como está.

- [ ] **Step 7: Formatar e commitar**

```bash
"$(go env GOROOT)/bin/gofmt" -l internal/repository/alert_repository.go internal/repository/alert_repository_test.go
git add migrations/000006_add_alerts_is_demo.up.sql migrations/000006_add_alerts_is_demo.down.sql internal/repository/alert_repository.go internal/repository/alert_repository_test.go docs/superpowers/specs/2026-11-09-demo-alert-generator-design.md
git commit -m "feat(db): add alerts.is_demo and keep demo alerts out of the real scan

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```
Expected: `gofmt -l` não imprime nada.

---

### Task 2: `DemoRepository`

**Files:**
- Create: `internal/repository/demo_repository.go`
- Create: `internal/repository/demo_repository_test.go`

- [ ] **Step 1: Escrever os testes que falham**

`internal/repository/demo_repository_test.go`:

```go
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
```

- [ ] **Step 2: Rodar e ver falhar**

Run: `TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" go test ./internal/repository/ -run DemoRepository 2>&1 | tail -10`
Expected: erro de compilação `undefined: repository.NewDemoRepository`.

- [ ] **Step 3: Implementar o repository**

`internal/repository/demo_repository.go`:

```go
package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GuilhermePain/agrolang-api/internal/model"
)

// invalidTextRepresentation is Postgres' SQLSTATE for a malformed UUID.
const invalidTextRepresentation = "22P02"

// DemoRepository backs the pitch/demo alert generator. Every method is scoped
// to the user and only ever touches rows of alerts flagged is_demo.
type DemoRepository struct {
	pool *pgxpool.Pool
}

func NewDemoRepository(pool *pgxpool.Pool) *DemoRepository {
	return &DemoRepository{pool: pool}
}

// DemoTarget is what the generator needs about a property it may fire at.
type DemoTarget struct {
	PropertyID string
	ProducerID string
	Phone      string
}

// TargetForUser returns the property's producer data, but only if the
// property belongs to the user. Missing, foreign and malformed IDs all yield
// ErrNotFound.
func (r *DemoRepository) TargetForUser(ctx context.Context, propertyID, userID string) (DemoTarget, error) {
	const query = `
		SELECT p.id, pr.id, pr.whatsapp_phone
		FROM properties p
		JOIN producers pr ON pr.id = p.producer_id
		WHERE p.id = $1 AND pr.user_id = $2`

	var t DemoTarget
	err := r.pool.QueryRow(ctx, query, propertyID, userID).Scan(&t.PropertyID, &t.ProducerID, &t.Phone)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return DemoTarget{}, ErrNotFound
	}
	if err != nil {
		return DemoTarget{}, fmt.Errorf("repository: demo target: %w", err)
	}
	return t, nil
}

// CreateAlert inserts an alert flagged is_demo.
func (r *DemoRepository) CreateAlert(ctx context.Context, a model.Alert) (model.Alert, error) {
	const query = `
		INSERT INTO alerts (property_id, level, alert_type, period_start, period_end, is_demo)
		VALUES ($1, $2, $3, $4, $5, true)
		RETURNING id, property_id, level, alert_type, period_start, period_end, triggered_at, resolved_at`

	var created model.Alert
	err := r.pool.QueryRow(ctx, query, a.PropertyID, a.Level, a.AlertType, a.PeriodStart, a.PeriodEnd).Scan(
		&created.ID, &created.PropertyID, &created.Level, &created.AlertType,
		&created.PeriodStart, &created.PeriodEnd, &created.TriggeredAt, &created.ResolvedAt,
	)
	if err != nil {
		return model.Alert{}, fmt.Errorf("repository: create demo alert: %w", err)
	}
	return created, nil
}

// AdvanceLogForUser moves a demo notification one step: sent -> delivered ->
// read. A log that is missing, foreign, tied to a real alert or already read
// yields ErrNotFound.
func (r *DemoRepository) AdvanceLogForUser(ctx context.Context, logID, userID string) (model.NotificationLog, error) {
	const query = `
		UPDATE notification_logs n
		SET status       = CASE n.status WHEN 'sent' THEN 'delivered' ELSE 'read' END,
		    delivered_at = CASE n.status WHEN 'sent' THEN now() ELSE COALESCE(n.delivered_at, now()) END,
		    read_at      = CASE n.status WHEN 'sent' THEN n.read_at ELSE now() END
		FROM alerts a, producers pr
		WHERE n.id = $1
		  AND n.status IN ('sent', 'delivered')
		  AND a.id = n.alert_id AND a.is_demo
		  AND pr.id = n.producer_id AND pr.user_id = $2
		RETURNING n.id, n.alert_id, n.producer_id, n.property_id, n.phone, n.message, n.status,
		          n.sent_at, n.delivered_at, n.read_at, n.error_message`

	var n model.NotificationLog
	err := r.pool.QueryRow(ctx, query, logID, userID).Scan(
		&n.ID, &n.AlertID, &n.ProducerID, &n.PropertyID,
		&n.Phone, &n.Message, &n.Status, &n.SentAt,
		&n.DeliveredAt, &n.ReadAt, &n.ErrorMessage,
	)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return model.NotificationLog{}, ErrNotFound
	}
	if err != nil {
		return model.NotificationLog{}, fmt.Errorf("repository: advance demo log: %w", err)
	}
	return n, nil
}

// ResolveForUser resolves the user's open demo alerts and returns how many.
func (r *DemoRepository) ResolveForUser(ctx context.Context, userID string) (int, error) {
	const query = `
		UPDATE alerts a
		SET resolved_at = now()
		FROM properties p, producers pr
		WHERE a.is_demo AND a.resolved_at IS NULL
		  AND p.id = a.property_id
		  AND pr.id = p.producer_id AND pr.user_id = $1`

	res, err := r.pool.Exec(ctx, query, userID)
	if err != nil {
		return 0, fmt.Errorf("repository: resolve demo alerts: %w", err)
	}
	return int(res.RowsAffected()), nil
}

// ClearForUser deletes the user's demo alerts and the notification logs tied
// to them, and returns how many alerts were removed. Logs go first because
// their alert_id FK is ON DELETE SET NULL and would otherwise leave orphans.
func (r *DemoRepository) ClearForUser(ctx context.Context, userID string) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("repository: clear demo begin: %w", err)
	}
	defer tx.Rollback(ctx)

	const deleteLogs = `
		DELETE FROM notification_logs n
		USING alerts a, producers pr
		WHERE a.id = n.alert_id AND a.is_demo
		  AND pr.id = n.producer_id AND pr.user_id = $1`
	if _, err := tx.Exec(ctx, deleteLogs, userID); err != nil {
		return 0, fmt.Errorf("repository: clear demo logs: %w", err)
	}

	const deleteAlerts = `
		DELETE FROM alerts a
		USING properties p, producers pr
		WHERE a.is_demo
		  AND p.id = a.property_id
		  AND pr.id = p.producer_id AND pr.user_id = $1`
	res, err := tx.Exec(ctx, deleteAlerts, userID)
	if err != nil {
		return 0, fmt.Errorf("repository: clear demo alerts: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("repository: clear demo commit: %w", err)
	}
	return int(res.RowsAffected()), nil
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == invalidTextRepresentation
}
```

- [ ] **Step 4: Rodar e ver passar**

Run: `TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable" go test ./internal/repository/ -run DemoRepository -v 2>&1 | tail -25`
Expected: 6 testes PASS.

Se `AdvanceLogForUser` falhar no passo 2 por `read_at`, confira o `CASE`: no primeiro avanço `read_at` deve permanecer `NULL`.

- [ ] **Step 5: Formatar e commitar**

```bash
"$(go env GOROOT)/bin/gofmt" -l internal/repository/demo_repository.go internal/repository/demo_repository_test.go
git add internal/repository/demo_repository.go internal/repository/demo_repository_test.go
git commit -m "feat(repository): add DemoRepository for the pitch alert generator

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 3: Pacote `push` (interface + noop)

**Files:**
- Create: `internal/push/push.go`
- Create: `internal/push/push_test.go`

- [ ] **Step 1: Escrever o teste que falha**

`internal/push/push_test.go`:

```go
package push_test

import (
	"context"
	"errors"
	"testing"

	"github.com/GuilhermePain/agrolang-api/internal/push"
)

func TestNoop_ReportsUnavailable(t *testing.T) {
	var s push.Sender = push.Noop{}

	err := s.Send(context.Background(), "user-1", "title", "body")

	if !errors.Is(err, push.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}
```

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./internal/push/ 2>&1 | tail -5`
Expected: `undefined: push.Sender` / pacote sem Go files.

- [ ] **Step 3: Implementar**

`internal/push/push.go`:

```go
// Package push is the seam for Web Push notifications. Phase 1 of the demo
// generator ships only the noop sender; the PWA work swaps in a real one.
package push

import (
	"context"
	"errors"
)

// ErrUnavailable means no push backend is configured. Callers report it as
// "unavailable", not as a failure.
var ErrUnavailable = errors.New("push: no sender configured")

// Sender delivers a push notification to every device the user subscribed.
type Sender interface {
	Send(ctx context.Context, userID, title, body string) error
}

// Noop is the sender used until real push exists.
type Noop struct{}

func (Noop) Send(context.Context, string, string, string) error {
	return ErrUnavailable
}
```

- [ ] **Step 4: Rodar e ver passar**

Run: `go test ./internal/push/ -v 2>&1 | tail -5`
Expected: PASS.

- [ ] **Step 5: Commitar**

```bash
"$(go env GOROOT)/bin/gofmt" -l internal/push/
git add internal/push/
git commit -m "feat(push): add Sender seam with a noop implementation

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 4: `DemoHandler`

**Files:**
- Create: `internal/handler/demo_handler.go`
- Create: `internal/handler/demo_handler_test.go`

- [ ] **Step 1: Escrever os testes que falham**

`internal/handler/demo_handler_test.go`:

```go
package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GuilhermePain/agrolang-api/internal/handler"
	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/push"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
)

// fakeDemoStore knows only the test user's properties; any other property ID
// behaves like a missing or foreign one.
type fakeDemoStore struct {
	targets      map[string]repository.DemoTarget
	created      []model.Alert
	targetFor    string
	advancedFor  string
	resolvedFor  string
	clearedFor   string
	advanceLogID string
}

func (f *fakeDemoStore) TargetForUser(_ context.Context, propertyID, userID string) (repository.DemoTarget, error) {
	f.targetFor = userID
	t, ok := f.targets[propertyID]
	if !ok {
		return repository.DemoTarget{}, repository.ErrNotFound
	}
	return t, nil
}

func (f *fakeDemoStore) CreateAlert(_ context.Context, a model.Alert) (model.Alert, error) {
	a.ID = "alert-1"
	a.TriggeredAt = time.Now()
	f.created = append(f.created, a)
	return a, nil
}

func (f *fakeDemoStore) AdvanceLogForUser(_ context.Context, logID, userID string) (model.NotificationLog, error) {
	f.advancedFor = userID
	f.advanceLogID = logID
	if logID != "log-1" {
		return model.NotificationLog{}, repository.ErrNotFound
	}
	return model.NotificationLog{ID: logID, Status: model.NotificationStatusDelivered}, nil
}

func (f *fakeDemoStore) ResolveForUser(_ context.Context, userID string) (int, error) {
	f.resolvedFor = userID
	return 2, nil
}

func (f *fakeDemoStore) ClearForUser(_ context.Context, userID string) (int, error) {
	f.clearedFor = userID
	return 3, nil
}

type fakeLogCreator struct {
	created []model.NotificationLog
}

func (f *fakeLogCreator) Create(_ context.Context, n model.NotificationLog) (model.NotificationLog, error) {
	n.ID = "log-1"
	n.SentAt = time.Now()
	f.created = append(f.created, n)
	return n, nil
}

type fakePush struct {
	err     error
	calls   int
	gotUser string
}

func (f *fakePush) Send(_ context.Context, userID, _, _ string) error {
	f.calls++
	f.gotUser = userID
	return f.err
}

type demoResp struct {
	Alert        model.Alert            `json:"alert"`
	Notification *model.NotificationLog `json:"notification"`
	Message      string                 `json:"message"`
	WhatsApp     string                 `json:"whatsapp"`
	Push         string                 `json:"push"`
}

func newDemoFixture(phone string) (*http.ServeMux, *fakeDemoStore, *fakeLogCreator, *fakePush) {
	store := &fakeDemoStore{targets: map[string]repository.DemoTarget{
		"prop-1": {PropertyID: "prop-1", ProducerID: "prod-1", Phone: phone},
	}}
	logs := &fakeLogCreator{}
	sender := &fakePush{}
	mux := http.NewServeMux()
	handler.NewDemoHandler(store, logs, sender).Register(mux)
	return mux, store, logs, sender
}

func demoRequest(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	req := authed(httptest.NewRequest(method, path, strings.NewReader(body)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const frostBody = `{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["in_app","whatsapp"]}`

func TestDemoHandler_Create_WithWhatsApp(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", frostBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(store.created) != 1 || store.created[0].AlertType != "frost" || store.created[0].Level != "critical" || store.created[0].PropertyID != "prop-1" {
		t.Fatalf("unexpected alert stored: %+v", store.created)
	}
	if got.WhatsApp != "sent" || got.Push != "off" {
		t.Errorf("want whatsapp=sent push=off, got %q/%q", got.WhatsApp, got.Push)
	}
	if !strings.Contains(got.Message, "Risco de geada") {
		t.Errorf("message should be the real BuildMessage text, got %q", got.Message)
	}
	if len(logs.created) != 1 {
		t.Fatalf("want 1 log, got %d", len(logs.created))
	}
	log := logs.created[0]
	if log.AlertID == nil || *log.AlertID != "alert-1" || log.ProducerID != "prod-1" || log.Phone != "5581988887777" || log.Status != model.NotificationStatusSent || log.Message != got.Message {
		t.Errorf("unexpected log: %+v", log)
	}
	if got.Notification == nil || got.Notification.ID != "log-1" {
		t.Errorf("response should carry the created log, got %+v", got.Notification)
	}
	if store.targetFor != testUserID {
		t.Errorf("target lookup must be scoped to %q, got %q", testUserID, store.targetFor)
	}
}

func TestDemoHandler_Create_InAppOnly_SkipsWhatsApp(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
		`{"property_id":"prop-1","alert_type":"heavy_rain","level":"medium","channels":["in_app"]}`)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.WhatsApp != "off" || got.Notification != nil || len(logs.created) != 0 {
		t.Errorf("whatsapp off must not create a log; got %q, %+v", got.WhatsApp, got.Notification)
	}
	if len(store.created) != 1 {
		t.Errorf("the in-app alert is always created")
	}
}

func TestDemoHandler_Create_ProducerWithoutPhone_StillCreatesAlert(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("  ")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts", frostBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var got demoResp
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.WhatsApp != "skipped_no_phone" || got.Notification != nil {
		t.Errorf("want skipped_no_phone and no notification, got %q, %+v", got.WhatsApp, got.Notification)
	}
	if len(logs.created) != 0 || len(store.created) != 1 {
		t.Errorf("want 0 logs and 1 alert, got %d and %d", len(logs.created), len(store.created))
	}
}

func TestDemoHandler_Create_PushStates(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"sent", nil, "sent"},
		{"unavailable", push.ErrUnavailable, "unavailable"},
		{"failed", errors.New("boom"), "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux, _, _, sender := newDemoFixture("5581988887777")
			sender.err = tc.err

			rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
				`{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["in_app","push"]}`)

			if rec.Code != http.StatusCreated {
				t.Fatalf("a push problem must not fail the request, got %d: %s", rec.Code, rec.Body.String())
			}
			var got demoResp
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			if got.Push != tc.want {
				t.Errorf("want push=%q, got %q", tc.want, got.Push)
			}
			if sender.calls != 1 || sender.gotUser != testUserID {
				t.Errorf("want 1 send for %q, got %d for %q", testUserID, sender.calls, sender.gotUser)
			}
		})
	}
}

func TestDemoHandler_Create_ForeignProperty_Returns404(t *testing.T) {
	mux, store, logs, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/alerts",
		`{"property_id":"someone-elses","alert_type":"frost","level":"critical","channels":["whatsapp"]}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", rec.Code)
	}
	if len(store.created) != 0 || len(logs.created) != 0 {
		t.Error("nothing may be created for a foreign property")
	}
}

func TestDemoHandler_Create_InvalidInput_Returns400(t *testing.T) {
	cases := map[string]string{
		"malformed json":  `{not json`,
		"unknown type":    `{"property_id":"prop-1","alert_type":"tornado","level":"critical","channels":[]}`,
		"low level":       `{"property_id":"prop-1","alert_type":"frost","level":"low","channels":[]}`,
		"unknown level":   `{"property_id":"prop-1","alert_type":"frost","level":"apocalypse","channels":[]}`,
		"unknown channel": `{"property_id":"prop-1","alert_type":"frost","level":"critical","channels":["sms"]}`,
		"missing property": `{"alert_type":"frost","level":"critical","channels":[]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			mux, store, _, _ := newDemoFixture("5581988887777")

			rec := demoRequest(mux, http.MethodPost, "/demo/alerts", body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("want 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if len(store.created) != 0 {
				t.Error("nothing may be created for invalid input")
			}
		})
	}
}

func TestDemoHandler_Advance(t *testing.T) {
	mux, store, _, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/notifications/log-1/advance", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var log model.NotificationLog
	_ = json.Unmarshal(rec.Body.Bytes(), &log)
	if log.Status != model.NotificationStatusDelivered || store.advancedFor != testUserID {
		t.Errorf("unexpected advance result: %+v for %q", log, store.advancedFor)
	}

	rec = demoRequest(mux, http.MethodPost, "/demo/notifications/other/advance", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown log: want 404, got %d", rec.Code)
	}
}

func TestDemoHandler_Resolve_And_Clear(t *testing.T) {
	mux, store, _, _ := newDemoFixture("5581988887777")

	rec := demoRequest(mux, http.MethodPost, "/demo/resolve", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resolved":2`) {
		t.Fatalf("resolve: got %d %s", rec.Code, rec.Body.String())
	}
	if store.resolvedFor != testUserID {
		t.Errorf("resolve must be scoped to %q, got %q", testUserID, store.resolvedFor)
	}

	rec = demoRequest(mux, http.MethodDelete, "/demo/alerts", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":3`) {
		t.Fatalf("clear: got %d %s", rec.Code, rec.Body.String())
	}
	if store.clearedFor != testUserID {
		t.Errorf("clear must be scoped to %q, got %q", testUserID, store.clearedFor)
	}
}

func TestDemoHandler_WithoutUser_Returns401(t *testing.T) {
	mux, store, logs, sender := newDemoFixture("5581988887777")

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/demo/alerts", frostBody},
		{http.MethodPost, "/demo/notifications/log-1/advance", ""},
		{http.MethodPost, "/demo/resolve", ""},
		{http.MethodDelete, "/demo/alerts", ""},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: want 401, got %d", tc.method, tc.path, rec.Code)
		}
	}
	if len(store.created) != 0 || len(logs.created) != 0 || sender.calls != 0 || store.resolvedFor != "" || store.clearedFor != "" {
		t.Error("unauthenticated requests must have no side effects")
	}
}
```

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./internal/handler/ -run DemoHandler 2>&1 | tail -10`
Expected: erro de compilação `undefined: handler.NewDemoHandler`.

- [ ] **Step 3: Implementar o handler**

`internal/handler/demo_handler.go`:

```go
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/notifier"
	"github.com/GuilhermePain/agrolang-api/internal/push"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
	"github.com/GuilhermePain/agrolang-api/internal/service/risk"
)

const (
	channelInApp    = "in_app"
	channelWhatsApp = "whatsapp"
	channelPush     = "push"

	demoAlertDuration = 48 * time.Hour
)

var demoAlertTypes = map[string]risk.Alert{
	string(risk.AlertSevereWaterStress): risk.AlertSevereWaterStress,
	string(risk.AlertFrost):             risk.AlertFrost,
	string(risk.AlertHeatWave):          risk.AlertHeatWave,
	string(risk.AlertHeavyRain):         risk.AlertHeavyRain,
}

var demoLevels = map[string]risk.Level{
	string(risk.LevelMedium):   risk.LevelMedium,
	string(risk.LevelCritical): risk.LevelCritical,
}

type DemoStore interface {
	TargetForUser(ctx context.Context, propertyID, userID string) (repository.DemoTarget, error)
	CreateAlert(ctx context.Context, a model.Alert) (model.Alert, error)
	AdvanceLogForUser(ctx context.Context, logID, userID string) (model.NotificationLog, error)
	ResolveForUser(ctx context.Context, userID string) (int, error)
	ClearForUser(ctx context.Context, userID string) (int, error)
}

// DemoLogCreator writes the WhatsApp audit log; NotificationRepository
// already satisfies it.
type DemoLogCreator interface {
	Create(ctx context.Context, n model.NotificationLog) (model.NotificationLog, error)
}

// DemoHandler powers the pitch alert generator. It writes through the same
// tables as the real pipeline (alerts flagged is_demo, notification_logs)
// so the app reacts exactly as it would in production. Nothing is sent to
// WhatsApp. Mount it behind RequireSession.
type DemoHandler struct {
	store  DemoStore
	logs   DemoLogCreator
	pusher push.Sender
}

func NewDemoHandler(store DemoStore, logs DemoLogCreator, pusher push.Sender) *DemoHandler {
	return &DemoHandler{store: store, logs: logs, pusher: pusher}
}

func (h *DemoHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /demo/alerts", h.create)
	mux.HandleFunc("DELETE /demo/alerts", h.clear)
	mux.HandleFunc("POST /demo/resolve", h.resolve)
	mux.HandleFunc("POST /demo/notifications/{id}/advance", h.advance)
}

type createDemoAlertRequest struct {
	PropertyID string   `json:"property_id"`
	AlertType  string   `json:"alert_type"`
	Level      string   `json:"level"`
	Channels   []string `json:"channels"`
}

type demoAlertResponse struct {
	Alert        model.Alert            `json:"alert"`
	Notification *model.NotificationLog `json:"notification"`
	Message      string                 `json:"message"`
	// WhatsApp is "off", "sent" or "skipped_no_phone".
	WhatsApp string `json:"whatsapp"`
	// Push is "off", "sent", "unavailable" or "failed".
	Push string `json:"push"`
}

func (h *DemoHandler) create(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	var req createDemoAlertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	alertType, level, channels, fields := validateDemoRequest(req)
	if len(fields) > 0 {
		writeFieldErrors(w, http.StatusBadRequest, "invalid demo alert", fields)
		return
	}

	target, err := h.store.TargetForUser(r.Context(), req.PropertyID, user.ID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "property not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load property")
		return
	}

	start := time.Now()
	end := start.Add(demoAlertDuration)
	message := notifier.BuildMessage(risk.Result{Level: level, Alert: alertType, PeriodStart: start, PeriodEnd: end}, start, end)

	created, err := h.store.CreateAlert(r.Context(), model.Alert{
		PropertyID:  target.PropertyID,
		Level:       string(level),
		AlertType:   string(alertType),
		PeriodStart: start,
		PeriodEnd:   end,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create alert")
		return
	}

	resp := demoAlertResponse{Alert: created, Message: message, WhatsApp: "off", Push: "off"}

	if channels[channelWhatsApp] {
		if strings.TrimSpace(target.Phone) == "" {
			resp.WhatsApp = "skipped_no_phone"
		} else {
			propertyID := target.PropertyID
			log, err := h.logs.Create(r.Context(), model.NotificationLog{
				AlertID:    &created.ID,
				ProducerID: target.ProducerID,
				PropertyID: &propertyID,
				Phone:      target.Phone,
				Message:    message,
				Status:     model.NotificationStatusSent,
			})
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to create notification log")
				return
			}
			resp.Notification = &log
			resp.WhatsApp = "sent"
		}
	}

	if channels[channelPush] {
		title, _, _ := strings.Cut(message, "\n")
		switch err := h.pusher.Send(r.Context(), user.ID, title, message); {
		case err == nil:
			resp.Push = "sent"
		case errors.Is(err, push.ErrUnavailable):
			resp.Push = "unavailable"
		default:
			resp.Push = "failed"
		}
	}

	writeJSON(w, http.StatusCreated, resp)
}

func validateDemoRequest(req createDemoAlertRequest) (risk.Alert, risk.Level, map[string]bool, map[string]string) {
	fields := map[string]string{}

	if strings.TrimSpace(req.PropertyID) == "" {
		fields["property_id"] = "required"
	}
	alertType, ok := demoAlertTypes[req.AlertType]
	if !ok {
		fields["alert_type"] = "invalid"
	}
	level, ok := demoLevels[req.Level]
	if !ok {
		fields["level"] = "invalid"
	}

	channels := make(map[string]bool, len(req.Channels))
	for _, c := range req.Channels {
		switch c {
		case channelInApp, channelWhatsApp, channelPush:
			channels[c] = true
		default:
			fields["channels"] = "invalid"
		}
	}
	return alertType, level, channels, fields
}

func (h *DemoHandler) advance(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	log, err := h.store.AdvanceLogForUser(r.Context(), r.PathValue("id"), user.ID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "notification not found or already read")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to advance notification")
		return
	}
	writeJSON(w, http.StatusOK, log)
}

func (h *DemoHandler) resolve(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	n, err := h.store.ResolveForUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve demo alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"resolved": n})
}

func (h *DemoHandler) clear(w http.ResponseWriter, r *http.Request) {
	user, ok := requireUser(w, r)
	if !ok {
		return
	}

	n, err := h.store.ClearForUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to clear demo alerts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}
```

- [ ] **Step 4: Rodar e ver passar**

Run: `go test ./internal/handler/ -run DemoHandler -v 2>&1 | tail -30`
Expected: todos PASS. Em seguida `go vet ./internal/handler/ ./internal/push/ ./internal/repository/` sem saída.

Nota: o struct literal do mapa `cases` em `TestDemoHandler_Create_InvalidInput_Returns400` tem chaves de tamanhos diferentes; rode `"$(go env GOROOT)/bin/gofmt" -l internal/handler/demo_handler_test.go` e, se listar o arquivo, aplique `"$(go env GOROOT)/bin/gofmt" -w internal/handler/demo_handler_test.go` (somente nesse arquivo).

- [ ] **Step 5: Commitar**

```bash
"$(go env GOROOT)/bin/gofmt" -l internal/handler/demo_handler.go internal/handler/demo_handler_test.go
git add internal/handler/demo_handler.go internal/handler/demo_handler_test.go
git commit -m "feat(handler): add /demo endpoints for the pitch alert generator

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 5: Ligar o handler no roteador e no `main`

**Files:**
- Modify: `cmd/api/main.go`
- Modify: `cmd/api/router_test.go`

- [ ] **Step 1: Atualizar o teste do roteador (falha primeiro)**

Em `cmd/api/router_test.go`:

1. Em `testRouter`, acrescente o campo depois de `scan:`:
```go
		demo:          handler.NewDemoHandler(nil, nil, push.Noop{}),
```
2. Acrescente o import `"github.com/GuilhermePain/agrolang-api/internal/push"`.
3. Na lista `routes` de `TestRouter_ProtectedRoutesRequireSession`, logo após a linha `{"GET", "/notifications"},`, insira:
```go
		{"POST", "/demo/alerts"},
		{"DELETE", "/demo/alerts"},
		{"POST", "/demo/resolve"},
		{"POST", "/demo/notifications/x/advance"},
```

- [ ] **Step 2: Rodar e ver falhar**

Run: `go test ./cmd/api/ 2>&1 | tail -10`
Expected: erro de compilação `unknown field demo in struct literal of type routerDeps`.

- [ ] **Step 3: Implementar a ligação**

Em `cmd/api/main.go`:

1. Imports: acrescente `"github.com/GuilhermePain/agrolang-api/internal/push"` (ordem alfabética entre `notifier` e `repository`).
2. Em `main()`, depois de `notificationRepo := ...`:
```go
	demoRepo := repository.NewDemoRepository(pool)
```
3. No literal `routerDeps{...}` de `main()`, depois de `scan: scanHandler,`:
```go
		demo:          handler.NewDemoHandler(demoRepo, notificationRepo, push.Noop{}),
```
4. Na struct `routerDeps`, depois de `scan *handler.ScanHandler`:
```go
	demo          *handler.DemoHandler
```
5. Em `newRouter`, depois de `d.notifications.Register(protected)`:
```go
	// Pitch/demo alert generator: logged-in users only, scoped to their own
	// properties (see DemoHandler).
	d.demo.Register(protected)
```

- [ ] **Step 4: Rodar a suíte inteira no banco de teste**

Run:
```bash
export TEST_DATABASE_URL="postgres://agrolang:agrolang@localhost:5432/agrolang_test?sslmode=disable"
go build ./... && go vet ./... && go test ./... 2>&1 | tail -20
```
Expected: build e vet limpos; todos os pacotes `ok`.

- [ ] **Step 5: Commitar**

```bash
"$(go env GOROOT)/bin/gofmt" -l cmd/api/main.go cmd/api/router_test.go
git add cmd/api/main.go cmd/api/router_test.go
git commit -m "feat(api): mount the demo generator routes behind the session gate

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 6: Lógica pura, cliente da API e server actions (web)

**Files:**
- Create: `web/lib/demo.ts`
- Create: `web/lib/demo.test.ts`
- Modify: `web/lib/api.ts`
- Create: `web/app/actions/demo.ts`

- [ ] **Step 1: Ler a documentação de server actions desta versão do Next**

Run: `ls web/node_modules/next/dist/docs/ | head -30` e abra o guia de *server actions / use server* (por exemplo `grep -ril "use server" web/node_modules/next/dist/docs | head`). Confirme que `"use server"` no topo do arquivo com funções `async` exportadas e `revalidatePath` continuam válidos (é o padrão de `web/app/actions/data.ts`).

- [ ] **Step 2: Escrever os testes que falham**

`web/lib/demo.test.ts`:

```ts
import { describe, expect, it } from "vitest";
import {
  DEMO_ALERT_TYPES,
  DEMO_PRESETS,
  channelsPayload,
  ticksFor,
  whatsappNotice,
  type DemoAlertResult,
} from "./demo";

function result(over: Partial<DemoAlertResult>): DemoAlertResult {
  return {
    alert: {
      id: "a1",
      property_id: "p1",
      level: "critical",
      alert_type: "frost",
      period_start: "2026-11-09T00:00:00Z",
      period_end: "2026-11-11T00:00:00Z",
      triggered_at: "2026-11-09T12:00:00Z",
      resolved_at: null,
    },
    notification: null,
    message: "Risco de geada",
    whatsapp: "off",
    push: "off",
    ...over,
  };
}

describe("DEMO_PRESETS", () => {
  it("has unique ids and only valid alert types and levels", () => {
    const ids = DEMO_PRESETS.map((p) => p.id);
    expect(new Set(ids).size).toBe(ids.length);
    const validTypes = DEMO_ALERT_TYPES.map((t) => t.value);
    for (const preset of DEMO_PRESETS) {
      expect(validTypes).toContain(preset.alertType);
      expect(["medium", "critical"]).toContain(preset.level);
    }
  });

  it("covers the four alert types the engine can raise", () => {
    expect(new Set(DEMO_PRESETS.map((p) => p.alertType))).toEqual(
      new Set(["severe_water_stress", "frost", "heat_wave", "heavy_rain"])
    );
  });
});

describe("ticksFor", () => {
  it("shows one grey tick when sent, two grey when delivered, two blue when read", () => {
    expect(ticksFor("sent")).toEqual({ count: 1, read: false });
    expect(ticksFor("delivered")).toEqual({ count: 2, read: false });
    expect(ticksFor("read")).toEqual({ count: 2, read: true });
  });

  it("falls back to a single tick for unknown or failed statuses", () => {
    expect(ticksFor("failed")).toEqual({ count: 1, read: false });
    expect(ticksFor("whatever")).toEqual({ count: 1, read: false });
  });
});

describe("channelsPayload", () => {
  it("always includes in_app and adds whatsapp only when asked", () => {
    expect(channelsPayload(false)).toEqual(["in_app"]);
    expect(channelsPayload(true)).toEqual(["in_app", "whatsapp"]);
  });
});

describe("whatsappNotice", () => {
  it("warns when the producer has no phone", () => {
    expect(whatsappNotice(result({ whatsapp: "skipped_no_phone" }))).toMatch(/telefone/i);
  });

  it("is null when nothing needs attention", () => {
    expect(whatsappNotice(result({ whatsapp: "sent" }))).toBeNull();
    expect(whatsappNotice(result({ whatsapp: "off" }))).toBeNull();
  });
});
```

- [ ] **Step 3: Rodar e ver falhar**

Run: `cd web && npx vitest run lib/demo.test.ts 2>&1 | tail -10`
Expected: FAIL, não encontra `./demo`.

- [ ] **Step 4: Implementar `web/lib/demo.ts`**

```ts
import type { Alert, NotificationLog, RiskLevel } from "./types";

export type DemoAlertType = "severe_water_stress" | "frost" | "heat_wave" | "heavy_rain";
export type DemoLevel = Exclude<RiskLevel, "low">;
export type DemoChannel = "in_app" | "whatsapp" | "push";

export type DemoPreset = {
  id: string;
  label: string;
  alertType: DemoAlertType;
  level: DemoLevel;
};

export const DEMO_ALERT_TYPES: { value: DemoAlertType; label: string }[] = [
  { value: "frost", label: "Geada" },
  { value: "heat_wave", label: "Onda de calor" },
  { value: "severe_water_stress", label: "Estresse hídrico severo" },
  { value: "heavy_rain", label: "Chuva forte" },
];

export const DEMO_LEVELS: { value: DemoLevel; label: string }[] = [
  { value: "critical", label: "Crítico" },
  { value: "medium", label: "Médio" },
];

export const DEMO_PRESETS: DemoPreset[] = [
  { id: "frost-critical", label: "Geada", alertType: "frost", level: "critical" },
  { id: "heat-critical", label: "Onda de calor", alertType: "heat_wave", level: "critical" },
  {
    id: "water-critical",
    label: "Estresse hídrico severo",
    alertType: "severe_water_stress",
    level: "critical",
  },
  { id: "rain-medium", label: "Chuva forte", alertType: "heavy_rain", level: "medium" },
];

/** Delay (ms) after generating before the page advances the WhatsApp ticks. */
export const DEMO_TICK_DELAYS_MS = { delivered: 2000, read: 5000 } as const;

export type DemoAlertResult = {
  alert: Alert;
  notification: NotificationLog | null;
  message: string;
  whatsapp: "off" | "sent" | "skipped_no_phone";
  push: "off" | "sent" | "unavailable" | "failed";
};

/** WhatsApp-style ticks for a delivery status. */
export function ticksFor(status: string): { count: 1 | 2; read: boolean } {
  if (status === "delivered") return { count: 2, read: false };
  if (status === "read") return { count: 2, read: true };
  return { count: 1, read: false };
}

/** In-app is always on (the alert itself); WhatsApp is optional. Push is added in phase 2. */
export function channelsPayload(whatsapp: boolean): DemoChannel[] {
  return whatsapp ? ["in_app", "whatsapp"] : ["in_app"];
}

/** A warning to show next to the result, or null when everything went as asked. */
export function whatsappNotice(result: DemoAlertResult): string | null {
  if (result.whatsapp === "skipped_no_phone") {
    return "O produtor desta propriedade não tem telefone cadastrado: o alerta in-app foi criado, mas nenhuma mensagem de WhatsApp foi registrada.";
  }
  return null;
}
```

- [ ] **Step 5: Rodar e ver passar**

Run: `cd web && npx vitest run lib/demo.test.ts 2>&1 | tail -10`
Expected: PASS.

- [ ] **Step 6: Chamadas da API (server-only)**

Em `web/lib/api.ts`:

1. Adicione ao import de `./demo` no topo (junto dos outros imports de tipos):
```ts
import type { DemoAlertResult, DemoChannel } from "./demo";
```
2. Ao final do arquivo, depois do bloco `// auth`:

```ts
// demo (pitch alert generator)

export type NewDemoAlert = {
  property_id: string;
  alert_type: string;
  level: string;
  channels: DemoChannel[];
};

export function createDemoAlert(payload: NewDemoAlert): Promise<DemoAlertResult> {
  return apiRequest<DemoAlertResult>("/demo/alerts", { method: "POST", body: payload });
}

export function advanceDemoNotification(id: string): Promise<NotificationLog> {
  return apiRequest<NotificationLog>(`/demo/notifications/${id}/advance`, { method: "POST", body: {} });
}

export function resolveDemoAlerts(): Promise<{ resolved: number }> {
  return apiRequest<{ resolved: number }>("/demo/resolve", { method: "POST", body: {} });
}

export function clearDemoAlerts(): Promise<{ deleted: number }> {
  return apiRequest<{ deleted: number }>("/demo/alerts", { method: "DELETE" });
}
```

- [ ] **Step 7: Server actions**

`web/app/actions/demo.ts`:

```ts
"use server";

import { revalidatePath } from "next/cache";
import {
  ApiError,
  advanceDemoNotification,
  clearDemoAlerts,
  createDemoAlert,
  resolveDemoAlerts,
  type NewDemoAlert,
} from "@/lib/api";
import type { DemoAlertResult } from "@/lib/demo";
import type { NotificationLog } from "@/lib/types";

export type DemoActionResult<T> = { ok: true; data: T } | { ok: false; error: string };

// Same contract as app/actions/data.ts: ApiErrors become a message for the
// UI, anything else (session redirects, network failures) is rethrown.
async function run<T>(call: () => Promise<T>, revalidate: boolean): Promise<DemoActionResult<T>> {
  try {
    const data = await call();
    if (revalidate) revalidatePath("/", "layout");
    return { ok: true, data };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, error: err.message };
    throw err;
  }
}

export async function generateDemoAlertAction(
  values: NewDemoAlert
): Promise<DemoActionResult<DemoAlertResult>> {
  return run(() => createDemoAlert(values), true);
}

// No revalidation: it fires on a timer to animate the ticks, and the other
// screen polls anyway.
export async function advanceDemoNotificationAction(
  id: string
): Promise<DemoActionResult<NotificationLog>> {
  return run(() => advanceDemoNotification(id), false);
}

export async function resolveDemoAlertsAction(): Promise<DemoActionResult<{ resolved: number }>> {
  return run(() => resolveDemoAlerts(), true);
}

export async function clearDemoAlertsAction(): Promise<DemoActionResult<{ deleted: number }>> {
  return run(() => clearDemoAlerts(), true);
}
```

- [ ] **Step 8: Typecheck, lint e testes**

Run (um por vez):
```bash
cd web && npx tsc --noEmit 2>&1 | tail -10
npx eslint lib/demo.ts lib/demo.test.ts lib/api.ts app/actions/demo.ts 2>&1 | tail -10
npx vitest run 2>&1 | tail -8
```
Expected: sem erros de tipo/lint; todos os testes passam.

- [ ] **Step 9: Commitar**

```bash
git add web/lib/demo.ts web/lib/demo.test.ts web/lib/api.ts web/app/actions/demo.ts
git commit -m "feat(web): add demo generator logic, API client and server actions

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 7: `AutoRefresh` no dashboard e em `/notifications`

**Files:**
- Create: `web/components/AutoRefresh.tsx`
- Modify: `web/app/page.tsx`
- Modify: `web/app/notifications/page.tsx`

- [ ] **Step 1: Confirmar `router.refresh()` na documentação desta versão**

Run: `grep -ril "router.refresh" web/node_modules/next/dist/docs | head -5` e leia o trecho de `useRouter`. Confirme que `refresh()` existe em `next/navigation` e re-busca os Server Components da rota atual preservando o estado do cliente.

- [ ] **Step 2: Criar o componente**

`web/components/AutoRefresh.tsx`:

```tsx
"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";

/**
 * Re-fetches the current route's server data on a timer, so a second screen
 * (the phone in the pitch) shows new alerts without a manual reload. Skips
 * ticks while the tab is hidden. Client state (view mode, map) is preserved.
 */
export default function AutoRefresh({ intervalMs = 5000 }: { intervalMs?: number }) {
  const router = useRouter();

  useEffect(() => {
    const id = setInterval(() => {
      if (document.visibilityState === "visible") router.refresh();
    }, intervalMs);
    return () => clearInterval(id);
  }, [router, intervalMs]);

  return null;
}
```

- [ ] **Step 3: Incluir nas duas páginas**

`web/app/page.tsx`:
- import (depois de `import DashboardView ...`): `import AutoRefresh from "@/components/AutoRefresh";`
- dentro do `<div className="flex flex-1 flex-col h-full min-h-0 overflow-y-auto lg:overflow-hidden">` de `Home`, como primeiro filho (antes do comentário `{/* CABEÇALHO COMPACTO ... */}`): `<AutoRefresh />`

`web/app/notifications/page.tsx`:
- import (depois de `import TriggerScanButton ...`): `import AutoRefresh from "@/components/AutoRefresh";`
- dentro do `<div className="mx-auto flex w-full max-w-6xl ...">`, como primeiro filho: `<AutoRefresh />`

- [ ] **Step 4: Typecheck e lint**

Run:
```bash
cd web && npx tsc --noEmit 2>&1 | tail -10
npx eslint components/AutoRefresh.tsx app/page.tsx app/notifications/page.tsx 2>&1 | tail -10
```
Expected: sem erros.

- [ ] **Step 5: Commitar**

```bash
git add web/components/AutoRefresh.tsx web/app/page.tsx web/app/notifications/page.tsx
git commit -m "feat(web): poll the dashboard and notifications so a second screen updates itself

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 8: Página `/demo`, painel e mockup de WhatsApp

**Files:**
- Create: `web/components/demo/WhatsAppMock.tsx`
- Create: `web/components/demo/DemoPanel.tsx`
- Create: `web/app/demo/page.tsx`

- [ ] **Step 1: Mockup de WhatsApp**

`web/components/demo/WhatsAppMock.tsx`:

```tsx
import { ticksFor } from "@/lib/demo";

type WhatsAppMockProps = {
  producerName: string;
  phone: string;
  message: string;
  sentAt: string;
  status: string;
};

export default function WhatsAppMock({ producerName, phone, message, sentAt, status }: WhatsAppMockProps) {
  const ticks = ticksFor(status);
  return (
    <div className="w-full max-w-sm overflow-hidden border-2 border-ink bg-[#efeae2] shadow-[var(--shadow-hard)]">
      <div className="flex items-center gap-3 bg-[#075e54] px-3 py-2 text-white">
        <span className="flex h-8 w-8 items-center justify-center rounded-full bg-white/20 font-mono text-xs font-bold">
          {producerName.slice(0, 1).toUpperCase()}
        </span>
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold">AgroResiliente &rarr; {producerName}</p>
          <p className="truncate font-mono text-[10px] opacity-80">{phone}</p>
        </div>
      </div>

      <div className="p-3">
        <div className="ml-auto max-w-[90%] rounded-lg rounded-tr-none bg-[#d9fdd3] px-3 py-2 text-sm text-black shadow-sm">
          <p className="whitespace-pre-line">{message}</p>
          <p className="mt-1 flex items-center justify-end gap-1 font-mono text-[10px] text-black/50">
            <span>{new Date(sentAt).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })}</span>
            <span
              aria-label={ticks.read ? "Lida" : ticks.count === 2 ? "Entregue" : "Enviada"}
              className={`text-xs font-bold leading-none ${ticks.read ? "text-sky-500" : "text-black/40"}`}
            >
              {ticks.count === 2 ? "✓✓" : "✓"}
            </span>
          </p>
        </div>
      </div>
    </div>
  );
}
```

- [ ] **Step 2: Painel do gerador**

`web/components/demo/DemoPanel.tsx`:

```tsx
"use client";

import { useEffect, useRef, useState } from "react";
import {
  advanceDemoNotificationAction,
  clearDemoAlertsAction,
  generateDemoAlertAction,
  resolveDemoAlertsAction,
} from "@/app/actions/demo";
import {
  DEMO_ALERT_TYPES,
  DEMO_LEVELS,
  DEMO_PRESETS,
  DEMO_TICK_DELAYS_MS,
  channelsPayload,
  whatsappNotice,
  type DemoAlertResult,
  type DemoAlertType,
  type DemoLevel,
} from "@/lib/demo";
import { riskLabels } from "@/lib/risk";
import type { RiskLevel } from "@/lib/types";
import WhatsAppMock from "./WhatsAppMock";

export type DemoPropertyOption = {
  id: string;
  label: string;
  producerName: string;
  risk: RiskLevel;
};

type Run = {
  key: string;
  propertyLabel: string;
  producerName: string;
  result: DemoAlertResult;
  status: string;
};

const typeLabel = (v: string) => DEMO_ALERT_TYPES.find((t) => t.value === v)?.label ?? v;

const btn =
  "border-2 border-ink bg-card px-3 py-2 font-mono text-xs font-semibold uppercase tracking-wide text-ink shadow-[2px_2px_0px_0px_rgba(0,0,0,1)] transition hover:bg-ink hover:text-paper active:translate-x-0.5 active:translate-y-0.5 disabled:opacity-50";

export default function DemoPanel({ properties }: { properties: DemoPropertyOption[] }) {
  const [propertyId, setPropertyId] = useState(properties[0]?.id ?? "");
  const [whatsapp, setWhatsapp] = useState(true);
  const [customOpen, setCustomOpen] = useState(false);
  const [customType, setCustomType] = useState<DemoAlertType>("frost");
  const [customLevel, setCustomLevel] = useState<DemoLevel>("critical");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [runs, setRuns] = useState<Run[]>([]);
  const timers = useRef<ReturnType<typeof setTimeout>[]>([]);

  useEffect(() => {
    const pending = timers.current;
    return () => pending.forEach(clearTimeout);
  }, []);

  const selected = properties.find((p) => p.id === propertyId);

  function setRunStatus(key: string, status: string) {
    setRuns((prev) => prev.map((r) => (r.key === key ? { ...r, status } : r)));
  }

  function scheduleTicks(key: string, notificationId: string) {
    const step = (delay: number, status: string) =>
      setTimeout(async () => {
        const res = await advanceDemoNotificationAction(notificationId);
        if (res.ok) setRunStatus(key, res.data.status);
      }, delay);
    timers.current.push(
      step(DEMO_TICK_DELAYS_MS.delivered, "delivered"),
      step(DEMO_TICK_DELAYS_MS.read, "read")
    );
  }

  async function generate(alertType: DemoAlertType, level: DemoLevel) {
    if (!selected) return;
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await generateDemoAlertAction({
        property_id: selected.id,
        alert_type: alertType,
        level,
        channels: channelsPayload(whatsapp),
      });
      if (!res.ok) {
        setError(res.error);
        return;
      }
      const key = res.data.alert.id;
      setRuns((prev) => [
        {
          key,
          propertyLabel: selected.label,
          producerName: selected.producerName,
          result: res.data,
          status: res.data.notification?.status ?? "sent",
        },
        ...prev,
      ]);
      setInfo(whatsappNotice(res.data));
      if (res.data.notification) scheduleTicks(key, res.data.notification.id);
    } finally {
      setBusy(false);
    }
  }

  async function backToNormal() {
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await resolveDemoAlertsAction();
      if (!res.ok) setError(res.error);
      else setInfo(`${res.data.resolved} alerta(s) de demonstração resolvido(s).`);
    } finally {
      setBusy(false);
    }
  }

  async function clearAll() {
    setBusy(true);
    setError(null);
    setInfo(null);
    try {
      const res = await clearDemoAlertsAction();
      if (!res.ok) {
        setError(res.error);
        return;
      }
      timers.current.forEach(clearTimeout);
      timers.current.length = 0;
      setRuns([]);
      setInfo(`${res.data.deleted} alerta(s) de demonstração apagado(s).`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,26rem)_1fr]">
      <section className="flex flex-col gap-5">
        <div>
          <label htmlFor="demo-property" className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Propriedade alvo
          </label>
          <select
            id="demo-property"
            value={propertyId}
            onChange={(e) => setPropertyId(e.target.value)}
            className="mt-1 min-h-11 w-full border-2 border-ink bg-card px-3 font-mono text-sm text-ink"
          >
            {properties.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label} · risco {riskLabels[p.risk].toLowerCase()}
              </option>
            ))}
          </select>
        </div>

        <fieldset className="flex flex-col gap-2">
          <legend className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Canais
          </legend>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink">
            <input type="checkbox" checked readOnly disabled className="h-4 w-4" />
            No aplicativo (sempre)
          </label>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink">
            <input
              type="checkbox"
              checked={whatsapp}
              onChange={(e) => setWhatsapp(e.target.checked)}
              className="h-4 w-4"
            />
            WhatsApp (log + mockup)
          </label>
          <label className="flex min-h-11 items-center gap-2 font-mono text-sm text-ink-soft">
            <input type="checkbox" disabled className="h-4 w-4" />
            Push no celular
            <span className="border border-line px-1.5 py-0.5 text-[10px] uppercase">aguardando PWA</span>
          </label>
        </fieldset>

        <div>
          <p className="font-mono text-[11px] font-semibold uppercase tracking-wide text-ink-soft">
            Gerar alerta
          </p>
          <div className="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-2">
            {DEMO_PRESETS.map((preset) => (
              <button
                key={preset.id}
                type="button"
                disabled={busy || !selected}
                onClick={() => generate(preset.alertType, preset.level)}
                className={`${btn} text-left ${preset.level === "critical" ? "border-risk-critical text-risk-critical" : "border-risk-medium text-risk-medium"}`}
              >
                {preset.label}
                <span className="block text-[10px] font-normal opacity-80">{riskLabels[preset.level]}</span>
              </button>
            ))}
          </div>
        </div>

        <div className="flex flex-wrap gap-2">
          <button type="button" disabled={busy} onClick={backToNormal} className={btn}>
            Voltar ao normal
          </button>
          <button type="button" disabled={busy} onClick={clearAll} className={btn}>
            Limpar alertas de demo
          </button>
        </div>

        <details open={customOpen} onToggle={(e) => setCustomOpen(e.currentTarget.open)} className="border-2 border-dashed border-line p-3">
          <summary className="cursor-pointer font-mono text-xs font-semibold uppercase tracking-wide text-ink">
            Modo personalizado
          </summary>
          <div className="mt-3 flex flex-col gap-3">
            <select
              aria-label="Tipo de alerta"
              value={customType}
              onChange={(e) => setCustomType(e.target.value as DemoAlertType)}
              className="min-h-11 border-2 border-ink bg-card px-3 font-mono text-sm"
            >
              {DEMO_ALERT_TYPES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </select>
            <select
              aria-label="Nível"
              value={customLevel}
              onChange={(e) => setCustomLevel(e.target.value as DemoLevel)}
              className="min-h-11 border-2 border-ink bg-card px-3 font-mono text-sm"
            >
              {DEMO_LEVELS.map((l) => (
                <option key={l.value} value={l.value}>
                  {l.label}
                </option>
              ))}
            </select>
            <button
              type="button"
              disabled={busy || !selected}
              onClick={() => generate(customType, customLevel)}
              className={btn}
            >
              Gerar
            </button>
          </div>
        </details>

        {error && (
          <p role="alert" className="border-2 border-risk-critical bg-risk-critical-bg px-3 py-2 font-mono text-xs text-risk-critical">
            {error}
          </p>
        )}
        {info && (
          <p role="status" className="border-2 border-risk-medium bg-risk-medium-bg px-3 py-2 font-mono text-xs text-ink">
            {info}
          </p>
        )}
      </section>

      <section aria-label="Alertas gerados" className="flex flex-col gap-4">
        {runs.length === 0 ? (
          <p className="border-2 border-dashed border-line px-4 py-6 font-mono text-sm text-ink-soft">
            Nenhum alerta gerado nesta sessão. Escolha uma propriedade e clique em um tipo de alerta.
          </p>
        ) : (
          runs.map((run) => (
            <article key={run.key} className="flex flex-col gap-3 border-2 border-ink bg-card p-4 shadow-[var(--shadow-hard)]">
              <header className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 className="font-display text-base font-semibold text-ink">
                    {typeLabel(run.result.alert.alert_type)}
                  </h3>
                  <p className="font-mono text-[11px] text-ink-soft">{run.propertyLabel}</p>
                </div>
                <span className="border-2 border-ink px-2 py-0.5 font-mono text-[10px] font-bold uppercase">
                  {riskLabels[run.result.alert.level]}
                </span>
              </header>
              <p className="font-mono text-[11px] text-ink-soft">
                No app: criado · WhatsApp: {run.result.whatsapp === "sent" ? "registrado" : run.result.whatsapp === "off" ? "desligado" : "sem telefone"} ·
                Push: {run.result.push === "off" ? "desligado" : run.result.push === "unavailable" ? "indisponível" : run.result.push === "sent" ? "enviado" : "falhou"}
              </p>
              {run.result.notification && (
                <WhatsAppMock
                  producerName={run.producerName}
                  phone={run.result.notification.phone}
                  message={run.result.message}
                  sentAt={run.result.notification.sent_at}
                  status={run.status}
                />
              )}
            </article>
          ))
        )}
      </section>
    </div>
  );
}
```

- [ ] **Step 3: Página `/demo`**

`web/app/demo/page.tsx`:

```tsx
import Link from "next/link";
import { unstable_rethrow } from "next/navigation";
import { getPropertyAlerts, listProducers, listProperties, type Producer, type Property } from "@/lib/api";
import { cropLabels, currentRiskLevel } from "@/lib/risk";
import { requireUser } from "@/lib/session";
import DemoPanel, { type DemoPropertyOption } from "@/components/demo/DemoPanel";

export const metadata = { title: "Gerador de alertas (demo)" };

export default async function DemoPage() {
  await requireUser();

  let options: DemoPropertyOption[] = [];
  let error: string | null = null;

  try {
    const [properties, producers] = await Promise.all([listProperties(), listProducers()]);
    const producerById = new Map<string, Producer>(producers.map((p) => [p.id, p]));
    options = await Promise.all(
      properties.map(async (property: Property) => {
        const producer = producerById.get(property.producer_id);
        const alerts = await getPropertyAlerts(property.id);
        const crop = cropLabels[property.crop.toLowerCase()] || property.crop;
        return {
          id: property.id,
          label: `${crop} · ${producer?.name ?? "Produtor"}`,
          producerName: producer?.name ?? "Produtor",
          risk: currentRiskLevel(alerts),
        };
      })
    );
  } catch (err) {
    unstable_rethrow(err);
    error = "Não foi possível carregar as propriedades. Verifique se a API está em execução.";
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 p-5 sm:p-8">
        <header className="border-b-2 border-ink pb-5">
          <Link
            href="/"
            className="inline-flex items-center gap-1.5 font-mono text-xs font-semibold uppercase tracking-wide text-accent"
          >
            &larr; Voltar ao mapa de risco
          </Link>
          <p className="mt-2 font-mono text-[11px] uppercase tracking-[0.25em] text-ink-soft">
            Apresentação &middot; alertas de demonstração
          </p>
          <h1 className="font-display text-3xl italic text-ink">Gerador de alertas</h1>
          <p className="mt-1 max-w-2xl text-sm text-ink-soft">
            Cria alertas no mesmo formato dos reais para mostrar como o produtor os recebe. Nenhuma mensagem é
            enviada de verdade. Abra o painel do produtor em outra tela: ele atualiza sozinho a cada poucos segundos.
          </p>
        </header>

        {error && (
          <p className="border-2 border-risk-critical bg-risk-critical-bg px-4 py-3 font-mono text-sm text-risk-critical">
            {error}
          </p>
        )}

        {!error && options.length === 0 ? (
          <div className="border-2 border-dashed border-line p-10 text-center font-mono text-sm text-ink-soft">
            Cadastre ao menos uma propriedade para gerar alertas de demonstração.
            <div className="mt-3">
              <Link
                href="/properties/new"
                className="inline-flex min-h-11 items-center border border-ink bg-accent px-3 font-mono text-[11px] font-semibold uppercase tracking-wide text-paper"
              >
                + Talhão
              </Link>
            </div>
          </div>
        ) : (
          !error && <DemoPanel properties={options} />
        )}
      </div>
    </div>
  );
}
```

- [ ] **Step 4: Typecheck, lint e testes**

Run (um por vez):
```bash
cd web && npx tsc --noEmit 2>&1 | tail -15
npx eslint components/demo app/demo 2>&1 | tail -15
npx vitest run 2>&1 | tail -8
```
Expected: sem erros. Se o lint reclamar de `react-hooks/refs` ou similar no `useEffect` do `timers`, ajuste mantendo o comportamento (limpar os timeouts no unmount).

- [ ] **Step 5: Commitar**

```bash
git add web/components/demo web/app/demo
git commit -m "feat(web): add the /demo alert generator page with WhatsApp mockup

Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>"
```

---

### Task 9: Verificação ponta a ponta no navegador

**Files:** nenhum (só verificação). Rode **uma coisa pesada por vez** e encerre o que iniciar.

- [ ] **Step 1: Aplicar a migration 000006 no banco de dev**

É aditivo (coluna com `DEFAULT false`) e só afeta o seu banco local:
```bash
migrate -path migrations -database "postgres://agrolang:agrolang@localhost:5432/agrolang?sslmode=disable" up
```
Expected: `6/u add_alerts_is_demo`.

- [ ] **Step 2: Subir a API na porta 8081**

Em um terminal em segundo plano (veja `internal/config` e o `.env`/README para as variáveis exigidas; use as mesmas do dev):
```bash
HTTP_PORT=8081 go run ./cmd/api
```
Expected: log `agrolang-api listening on :8081`. Confirme: `curl -s localhost:8081/health` → `{"status":"ok"}`.

- [ ] **Step 3: Apontar o web para a API e subir o Next**

Crie `web/.env.local` (já ignorado pelo git — confirme com `git check-ignore web/.env.local`) com `API_URL=http://localhost:8081` e rode `cd web && npm run dev` em segundo plano.

- [ ] **Step 4: Criar uma conta descartável e uma propriedade**

Use o formato de `web/lib/quiz/payload.ts` para montar o corpo de `POST /auth/signup` e crie a conta com `curl` (e-mail `demo-pitch@example.com`), ou percorra `/cadastro` no navegador. Depois cadastre um produtor **com telefone** (`55` + DDD + número) e uma propriedade pela interface.

- [ ] **Step 5: Verificar o fluxo no navegador (duas abas = duas telas)**

Abra a aba A em `/demo` e a aba B em `/` (modo "Modo Fácil (Produtor)" para ver os semáforos). Confira:
1. Em A, clique **Geada · Crítico**: aparece o card com o mockup de WhatsApp, 1 tick; em ~2 s vira 2 ticks; em ~5 s fica azul.
2. Em B (sem recarregar, em até ~5 s): o contador "Crítico" sobe, o feed de alertas ativos mostra "Geada" e o talhão fica crítico.
3. Em `/notifications`: o log aparece e o status muda de "Enviado" para "Entregue" e "Lido pelo Produtor".
4. Em A, clique **Voltar ao normal**: em B o talhão volta para baixo risco e a lista da propriedade mostra o alerta "Resolvido".
5. Gere outro alerta e clique **Limpar alertas de demo**: ele some de B e de `/notifications`.
6. Desmarque **WhatsApp** e gere: nenhum log novo em `/notifications`; o mockup não aparece.
7. Em `/demo`, confira que **Push** está desabilitado com a etiqueta "aguardando PWA".
8. Largura de celular (DevTools, 390 px): a página `/demo` rola e não tem scroll horizontal.
9. No desktop 1280×800, a página `/demo` rola dentro do `main` (o `lg:overflow-hidden` do layout não corta o conteúdo).

Se algum passo falhar, use `superpowers:systematic-debugging` antes de mexer no código.

- [ ] **Step 6: Limpar tudo que foi iniciado**

1. Clique **Limpar alertas de demo** (ou `DELETE /demo/alerts`) para não deixar linhas de demo no banco de dev.
2. Encerre o `npm run dev` e a API.
3. Apague `web/.env.local` (ou restaure o valor anterior, se existia).
4. `git status --short` deve estar limpo.

- [ ] **Step 7: Resumo final para o usuário**

Reporte: o que foi entregue; que a migration `000006` foi aplicada no banco de dev; que `AutoRefresh` faz polling de 5 s em `/` e `/notifications` para **todos** os usuários (custo: N+1 chamadas à API por tick, aceitável para a demo, mas vale ligar/desligar por flag depois); que `/demo` está acessível a qualquer usuário logado (decisão "só login"); e que o push ficou para a fase 2: quando o PWA terminar, implementar `push.Sender` real, ligar em `main.go` no lugar de `push.Noop{}` e habilitar o toggle "Push" em `DemoPanel` (enviando `"push"` em `channels`).

---

## Auto-revisão (cobertura do spec)

| Requisito do spec | Onde |
|---|---|
| Alerta in-app real (`is_demo`) | Tasks 1, 2, 4 |
| Log de WhatsApp com `BuildMessage` real + mockup | Tasks 4, 8 |
| Push como gancho (`PushSender` noop, estados `unavailable`/`failed`) | Tasks 3, 4 |
| Só login, escopado ao dono | Tasks 2, 4, 5 (SQL com `user_id`, 404 em alheio, 401 sem sessão) |
| `ResolveInactiveForProperty` ignora demo | Task 1 |
| `advance` sent → delivered → read | Tasks 2, 4, 8 |
| `DELETE /demo/alerts` apaga alertas e logs de demo | Tasks 2, 4 |
| `POST /demo/resolve` ("Voltar ao normal") | Tasks 1 (spec), 2, 4, 8 |
| Validação 400/404, produtor sem telefone | Task 4 |
| Polling ~5 s no dashboard e `/notifications` | Task 7 |
| Lógica pura testada em `web/lib` | Task 6 |
| Testes de repository em Postgres separado | Task 0 |
| Não tocar em `proxy.ts`, `layout.tsx`, `next.config.ts`, `sw.js` | nenhuma task os modifica; `/demo` passa pelo `proxy.ts` atual porque exige só o cookie de sessão |
