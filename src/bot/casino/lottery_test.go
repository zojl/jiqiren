package casino

import (
	"strconv"
	"strings"
	"testing"
)

// The casino must not lose in the long run: summing every one of the
// 10 000 ticket numbers' prizes gives the exact return, 94%.
func TestTicketReturnIsExact(t *testing.T) {
	var paid int64
	for number := 0; number < TicketCount; number++ {
		if prize, won := TicketPrizeFor(number); (won) {
			paid += prize.Multiplier
		}
	}

	if (paid != 9400) {
		t.Fatalf("10 000 tickets pay ×%d in total, want ×9400 (94%%)", paid)
	}
}

func TestTicketPrizeRanges(t *testing.T) {
	cases := map[int]int64{0: 1000, 1: 200, 5: 200, 6: 50, 25: 50, 26: 10, 125: 10, 126: 3, 725: 3, 726: 2, 1725: 2, 1726: 1, 3325: 1, 3326: 0, 9999: 0}
	for number, want := range cases {
		prize, won := TicketPrizeFor(number)
		if (won != (want > 0) || prize.Multiplier != want) {
			t.Errorf("ticket %d pays ×%d (won %v), want ×%d", number, prize.Multiplier, won, want)
		}
	}
}

// Vectors from an independent Python implementation written from the
// TicketCells doc comment — they pin what the in-browser verifier redoes.
func TestTicketVectors(t *testing.T) {
	cases := []struct {
		clientSeed string
		number int
		cells string
		multiplier int64
	}{
		{"hello", 222, "CJXBBBDZZ", 3},
		{"мой сид", 3691, "ZBXCDJLZB", 0},
		{"42", 583, "BDBJCBZXD", 3},
	}
	for _, c := range cases {
		ticket := DrawTicket(vectorServerSeed, c.clientSeed)
		if (ticket.Number != c.number || string(ticket.Cells[:]) != c.cells || ticket.Multiplier != c.multiplier) {
			t.Errorf("%q: got %d %s ×%d, want %d %s ×%d", c.clientSeed, ticket.Number, ticket.Cells[:], ticket.Multiplier, c.number, c.cells, c.multiplier)
		}
	}
}

// Whatever the seeds, a winning ticket shows exactly one triple — of its
// prize's symbol — and a losing one shows none.
func TestTicketCellsMatchThePrize(t *testing.T) {
	wins := 0
	for i := 0; i < 20000; i++ {
		ticket := DrawTicket(vectorServerSeed, "seed-"+strconv.Itoa(i))
		triples := []byte{}
		for _, symbol := range []byte(ticketSymbols) {
			count := strings.Count(string(ticket.Cells[:]), string(symbol))
			if (count > 3) {
				t.Fatalf("%s: %c × %d", ticket.Cells[:], symbol, count)
			}
			if (count == 3) {
				triples = append(triples, symbol)
			}
		}

		if (ticket.Multiplier > 0) {
			wins++
			if (len(triples) != 1 || triples[0] != ticket.Symbol) {
				t.Fatalf("winner %s (×%d, %c) shows triples %q", ticket.Cells[:], ticket.Multiplier, ticket.Symbol, triples)
			}
		} else if (len(triples) != 0) {
			t.Fatalf("loser %s shows triples %q", ticket.Cells[:], triples)
		}
	}

	// 33.26% of tickets win; 20 000 draws land within a couple of percent.
	if (wins < 6300 || wins > 7000) {
		t.Fatalf("%d winners out of 20 000", wins)
	}
}

func TestTicketClientSeed(t *testing.T) {
	if (TicketClientSeed("abc", 0) != "abc" || TicketClientSeed("abc", 1) != "abc#1" || TicketClientSeed("abc", 5) != "abc#5") {
		t.Fatal("ticket client seeds")
	}

	// The first ticket of a purchase is exactly a single ticket on that seed.
	if (DrawTicket(vectorServerSeed, TicketClientSeed("hello", 0)).Number != 222) {
		t.Fatal("first ticket must use the client seed as is")
	}
	if (DrawTicket(vectorServerSeed, TicketClientSeed("hello", 1)) == DrawTicket(vectorServerSeed, "hello")) {
		t.Fatal("the second ticket must differ from the first")
	}
}

func TestValidTicketCount(t *testing.T) {
	for count := 1; count <= MaxTicketsPerPurchase; count++ {
		if (ValidTicketCount(count) != nil) {
			t.Fatalf("%d tickets refused", count)
		}
	}
	if (ValidTicketCount(0) == nil || ValidTicketCount(7) == nil || ValidTicketCount(-1) == nil) {
		t.Fatal("bad counts accepted")
	}
}

func TestValidTicketPrice(t *testing.T) {
	if (ValidTicketPrice(1) != nil || ValidTicketPrice(maxTicketPrice) != nil) {
		t.Fatal("valid prices refused")
	}
	if (ValidTicketPrice(0) == nil || ValidTicketPrice(-3) == nil || ValidTicketPrice(maxTicketPrice+1) == nil) {
		t.Fatal("invalid prices accepted")
	}
}
