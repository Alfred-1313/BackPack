package manage

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestKharejOmniReverseMuxRevokesOnlyTheOldLogin(t *testing.T) {
	rules := []string{`^R:0[.]0[.]0[.]0:[0-9]+$`}
	before, _ := json.Marshal(map[string][]string{"backpack:previous-key": rules})
	after, err := rotatedOmniMuxAuth(before, "previous-key", "next-key")
	if err != nil {
		t.Fatal(err)
	}
	var users map[string][]string
	if json.Unmarshal(after, &users) != nil || len(users) != 1 ||
		!reflect.DeepEqual(users["backpack:next-key"], rules) {
		t.Fatal("Reverse Mux must keep the original allowed forwards and replace its login")
	}
	if _, err := rotatedOmniMuxAuth(after, "previous-key", "third-key"); err == nil {
		t.Fatal("a stale Setup must not replace a more recent transfer")
	}
	for _, invalid := range []string{`{}`, `{"backpack:previous-key":[],"another":[".*"]}`, `{"backpack:previous-key":[".*"],"another":[".*"]}`} {
		if _, err := rotatedOmniMuxAuth([]byte(invalid), "previous-key", "next-key"); err == nil {
			t.Fatal("an unrelated or incomplete auth file must not be overwritten")
		}
	}
}
