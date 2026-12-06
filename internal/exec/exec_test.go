package exec

import (
	"testing"

	"litebenchy/internal/suite"
)

func TestCellPhases(t *testing.T) {
	single := suite.TableB()[0]
	phases := cellPhases(single)
	if len(phases) != 1 {
		t.Fatalf("single phases = %d", len(phases))
	}
	if got := phaseLabel(single, phases[0]); got != "go:sqlite:read" {
		t.Fatalf("single label = %q", got)
	}

	combined := suite.CombinedAllStacksAllDBs()[1]
	phases = cellPhases(combined)
	if len(phases) != 2 {
		t.Fatalf("combined phases = %d", len(phases))
	}
	if got := phaseLabel(combined, phases[0]); got != "go:sqlite:read" {
		t.Fatalf("combined read label = %q", got)
	}
	if got := phaseLabel(combined, phases[1]); got != "go:sqlite:write" {
		t.Fatalf("combined write label = %q", got)
	}
}
