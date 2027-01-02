package handlers

import (
	"testing"

	"jiqiren/bot/database/model"
)

func TestActivityOperationLabels(t *testing.T) {
	cases := map[string]string{
		model.CasinoKindActivity + ":work": "работа",
		model.CasinoKindActivity + ":walk:x2": "прогулка ×2",
		model.CasinoKindActivity + ":swim": model.CasinoKindActivity + ":swim",
	}
	for kind, want := range cases {
		if got := casinoOperationLabel(kind, nil); (got != want) {
			t.Errorf("casinoOperationLabel(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestCasinoActivityOptions(t *testing.T) {
	options := casinoActivityOptions("walk")
	if (len(options) != 5 || options[0].Value != "" || options[0].Selected || !options[2].Selected || options[2].Value != "walk") {
		t.Fatalf("options = %+v", options)
	}
	if (!casinoActivityOptions("")[0].Selected) {
		t.Fatal("none should be selected by default")
	}
}
