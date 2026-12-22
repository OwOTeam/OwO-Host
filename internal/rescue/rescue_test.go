package rescue

import "testing"

func TestTheNextRoundStillRuns(t *testing.T) {
	rounds := 0
	for range 3 {
		Do("test", func() {
			rounds++
			var missing []int
			_ = missing[rounds]
		})
	}
	if rounds != 3 {
		t.Fatal(rounds)
	}
}
