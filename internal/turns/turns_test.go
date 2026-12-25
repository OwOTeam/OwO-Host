package turns

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
)

func TestOneAtATimeInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns Turns
		ctx := context.Background()
		first, err := turns.Take(ctx, "alice")
		if err != nil {
			t.Fatal(err)
		}
		var order []int
		for i := range 3 {
			go func() {
				done, _ := turns.Take(ctx, "alice")
				order = append(order, i)
				done()
			}()
			synctest.Wait()
		}
		if len(order) != 0 {
			t.Fatal("nobody waits")
		}
		other, err := turns.Take(ctx, "bob")
		if err != nil {
			t.Fatal("another name waits:", err)
		}
		other()
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := turns.Take(gone, "alice"); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		first()
		synctest.Wait()
		if !slices.Equal(order, []int{0, 1, 2}) || len(turns.list) != 0 {
			t.Fatalf("%v, %d names kept", order, len(turns.list))
		}
	})
}
