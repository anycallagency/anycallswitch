package anycall

import (
	"testing"
	"time"
)

func TestRefusalSticks(t *testing.T) {
	recent := time.Now().Add(-time.Hour)
	old := time.Now().Add(-(GraceHours + 1) * time.Hour)

	refused := License{Refused: true, Reason: "refused", LastOK: &recent}
	if l := noAnswer(refused, "timeout"); l.Active || !l.Refused || l.Reason != "refused" {
		t.Fatalf("a lost connection after a refusal must keep calls stopped: %+v", l)
	}
	if l := atStart(refused); l.Active || !l.Refused {
		t.Fatalf("a restart after a refusal must keep calls stopped: %+v", l)
	}

	good := License{Active: true, LastOK: &recent}
	if l := noAnswer(good, "timeout"); !l.Active {
		t.Fatalf("inside the grace calls go on: %+v", l)
	}
	if l := atStart(good); !l.Active {
		t.Fatalf("a restart inside the grace keeps calls going: %+v", l)
	}

	stale := License{Active: true, LastOK: &old}
	if l := noAnswer(stale, "timeout"); l.Active || l.Reason == "" {
		t.Fatalf("after the grace calls stop with a reason: %+v", l)
	}
	if l := atStart(stale); l.Active {
		t.Fatalf("a restart after the grace starts stopped: %+v", l)
	}
	future := time.Now().Add(48 * time.Hour)
	if l := noAnswer(License{Active: true, LastOK: &future}, "timeout"); l.Active {
		t.Fatalf("a last good check in the future must not keep calls going: %+v", l)
	}
	if l := atStart(License{Active: true, LastOK: &future}); l.Active {
		t.Fatalf("a restart with a last good check in the future starts stopped: %+v", l)
	}
	if l := atStart(License{}); l.Active || l.Reason == "" {
		t.Fatalf("an empty state starts stopped: %+v", l)
	}
}
