package execution

import "testing"

func TestConfluenceIsDisabledForLiveExecution(t *testing.T) {
	if len(ConfluenceOnlySymbols) != 0 {
		t.Errorf("ConfluenceOnlySymbols still enables %d symbols", len(ConfluenceOnlySymbols))
	}
	if len(ConfluenceBoostSymbols) != 0 {
		t.Errorf("ConfluenceBoostSymbols still enables %d symbols", len(ConfluenceBoostSymbols))
	}
}
