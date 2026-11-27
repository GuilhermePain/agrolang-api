package repository_test

import (
	"context"
	"testing"

	"github.com/GuilhermePain/agrolang-api/internal/model"
	"github.com/GuilhermePain/agrolang-api/internal/repository"
)

func TestPushRepository_SaveListDelete(t *testing.T) {
	pool := testPool(t)
	repo := repository.NewPushRepository(pool)
	ctx := context.Background()
	userA := createTestUser(t, pool, "push-a@exemplo.com")
	userB := createTestUser(t, pool, "push-b@exemplo.com")

	count := func(userID string) int {
		t.Helper()
		subs, err := repo.ListForUser(ctx, userID)
		if err != nil {
			t.Fatalf("ListForUser: %v", err)
		}
		return len(subs)
	}

	sub := model.PushSubscription{Endpoint: "https://fcm.googleapis.com/fcm/send/abc", P256dh: "key", Auth: "secret"}
	for i := 0; i < 2; i++ {
		if err := repo.Save(ctx, userA, sub); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	got, err := repo.ListForUser(ctx, userA)
	if err != nil || len(got) != 1 || got[0] != sub {
		t.Fatalf("saving twice must keep one row: %+v, %v", got, err)
	}

	// Same device, other account: the row moves.
	if err := repo.Save(ctx, userB, sub); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if count(userA) != 0 || count(userB) != 1 {
		t.Fatalf("endpoint must move to the new user: a=%d b=%d", count(userA), count(userB))
	}

	if err := repo.Delete(ctx, userA, sub.Endpoint); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if count(userB) != 1 {
		t.Fatal("another user must not delete the subscription")
	}
	if err := repo.Delete(ctx, userB, sub.Endpoint); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if count(userB) != 0 {
		t.Fatal("subscription not deleted")
	}
}
