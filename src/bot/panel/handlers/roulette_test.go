package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
)

func TestRouletteBoardIsLaidOutLikeATable(t *testing.T) {
	board := rouletteBoard()
	if (len(board) != 3) {
		t.Fatalf("%d rows", len(board))
	}

	seen := map[int]bool{}
	for _, row := range board {
		if (len(row) != 12) {
			t.Fatalf("row of %d", len(row))
		}
		for _, cell := range row {
			seen[cell.Number] = true
			if (cell.Color != casino.NumberColor(cell.Number)) {
				t.Fatalf("%d colored %s", cell.Number, cell.Color)
			}
		}
	}
	if (len(seen) != 36 || seen[0]) {
		t.Fatalf("board holds %d numbers", len(seen))
	}

	if (board[0][0].Number != 3 || board[0][11].Number != 36 || board[2][0].Number != 1 || board[2][11].Number != 34) {
		t.Fatal("top row is 3…36, bottom row 1…34")
	}
}

func TestBuildRouletteSpinView(t *testing.T) {
	spin := model.CasinoRouletteSpin{
		Id: 9,
		Number: 17,
		Bets: `[{"kind":"number","number":17,"amount":25},{"kind":"red","number":0,"amount":1000}]`,
		Stake: 1025,
		Payout: 900,
		ServerSeed: "seed",
		ServerSeedHash: "hash",
		ClientSeed: "client",
		Created: time.Date(2026, 12, 31, 12, 0, 5, 0, time.UTC),
	}

	view := buildRouletteSpinView(spin)
	if (view.Bets != "17 × 25, 🔴 × 1 000" || view.Color != casino.ColorBlack || view.Net != "−125" || view.IsWin) {
		t.Fatalf("view = %+v", view)
	}
	if (view.Date != "31.12.2026 15:00:05") {
		t.Fatalf("date %q, want MSK", view.Date)
	}

	spin.Payout = 1025 + 1
	if (!buildRouletteSpinView(spin).IsWin) {
		t.Fatal("more back than staked is a win")
	}
}

func TestRouletteTemplate(t *testing.T) {
	page := render(t, "casino_roulette", roulettePageData{
		Tabs: casinoTabsData{Active: "roulette"},
		Balance: "1 000",
		BalanceRaw: 1000,
		SeedHash: "abc123",
		Board: rouletteBoard(),
		Spins: []rouletteSpinView{{Id: 3, Number: 0, Color: "green", Bets: "0 × 1", ServerSeed: "s<eed", ClientSeed: `my "seed"`, Net: "+35", IsWin: true}},
	})

	for _, want := range []string{
		`data-seed-hash="abc123"`, `data-balance="1000"`, `data-bet-number="36"`, `data-bet-kind="red"`,
		`<a href="/panel/casino/roulette" class="active">рулетка</a>`,
		`data-server-seed="s&lt;eed"`, `data-client-seed="my &#34;seed&#34;"`,
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("roulette page lacks %q", want)
		}
	}

	// The fairness details are there, but folded away.
	details := strings.Index(page, `<details class="roulette-fairness">`)
	hash := strings.Index(page, `data-field="seedHash"`)
	closing := details + strings.Index(page[details:], `</details>`)
	if (details < 0 || hash < details || hash > closing || strings.Contains(page, `<details class="roulette-fairness" open`)) {
		t.Fatal("the seed hash must live inside the closed fairness spoiler")
	}
}

func TestCasinoOperationLabelsForRoulette(t *testing.T) {
	if (casinoOperationLabel(model.CasinoKindRouletteBet, nil) != "рулетка: ставка" || casinoOperationLabel(model.CasinoKindRouletteWin, nil) != "рулетка: выигрыш") {
		t.Fatal("roulette ledger labels")
	}
}
