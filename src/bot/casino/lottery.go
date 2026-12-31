package casino

import (
	"errors"
	"strconv"
)

// Instant lottery ticket: nine cells under a scratch-off layer. Three of
// the same symbol win that symbol's prize; a ticket holds at most one
// triple. The prize comes from a fixed table of 10 000 tickets, so the
// return is exact by construction: 9 400 / 10 000 = 94%.
//
// Provably fair, like the other games, from the same two seeds:
//
//  1. Ticket number = uniform 0…9999 from HMAC(server, client), ":1", …
//     (4-byte big-endian chunks below 4294960000, mod 10 000).
//  2. The number's range in the table gives the prize.
//  3. The layout comes from a second stream, HMAC(server,
//     client+":cells:0"), ":cells:1", … — see TicketCells.

const TicketCount = 10000

// TicketPrize is one row of the table: Count tickets out of TicketCount
// pay Multiplier × the ticket price, shown as three Symbol.
type TicketPrize struct {
	Symbol byte `json:"symbol"`
	Multiplier int64 `json:"multiplier"`
	Count int `json:"count"`
}

// ticketPrizes in table order: ticket numbers 0 → jackpot, 1–5 → 💎,
// 6–25 → 💻, and so on; numbers past the table (3326–9999) lose.
var ticketPrizes = []TicketPrize{
	{Symbol: SymbolJackpot, Multiplier: 1000, Count: 1},
	{Symbol: SymbolDiamond, Multiplier: 200, Count: 5},
	{Symbol: SymbolLaptop, Multiplier: 50, Count: 20},
	{Symbol: SymbolCool, Multiplier: 10, Count: 100},
	{Symbol: SymbolBox, Multiplier: 3, Count: 600},
	{Symbol: SymbolBulb, Multiplier: 2, Count: 1000},
	{Symbol: SymbolBed, Multiplier: 1, Count: 1600},
}

// ticketSymbols — every symbol a cell can show, in the fixed order the
// layout draws from.
const ticketSymbols = "JDLCBXZ"

func TicketPrizes() []TicketPrize {
	return ticketPrizes
}

// maxTicketPrice keeps a ×1000 prize far from int64 overflow. There's no
// price limit otherwise.
const maxTicketPrice = int64(1_000_000_000_000_000)

var ErrBadTicketPrice = errors.New("цена билета — целое число от 1")

func ValidTicketPrice(price int64) error {
	if (price < 1 || price > maxTicketPrice) {
		return ErrBadTicketPrice
	}

	return nil
}

// Up to six tickets can be bought at once, all on the one server seed
// whose hash the player saw: ticket i of a purchase is drawn with the
// client seed TicketClientSeed(clientSeed, i).
const MaxTicketsPerPurchase = 6

var ErrBadTicketCount = errors.New("билетов за раз — от 1 до 6")

func ValidTicketCount(count int) error {
	if (count < 1 || count > MaxTicketsPerPurchase) {
		return ErrBadTicketCount
	}

	return nil
}

// TicketClientSeed is the client seed ticket i of a purchase is drawn
// with: the player's own for the first ticket, then seed#1, seed#2, …
func TicketClientSeed(clientSeed string, index int) string {
	if (index == 0) {
		return clientSeed
	}

	return clientSeed + "#" + strconv.Itoa(index)
}

func TicketNumber(serverSeed string, clientSeed string) int {
	return newRoundsStream(serverSeed, clientSeed).below(TicketCount)
}

// TicketPrizeFor returns the prize for a ticket number, ok == false for a
// losing ticket.
func TicketPrizeFor(number int) (TicketPrize, bool) {
	upTo := 0
	for _, prize := range ticketPrizes {
		upTo += prize.Count
		if (number < upTo) {
			return prize, true
		}
	}

	return TicketPrize{}, false
}

// TicketCells lays out the nine cells, reading the ":cells:" stream:
//
//  1. pool = two of every symbol in "JDLCBXZ" order, except the winning
//     one when there is a prize (so no other symbol can make a triple);
//  2. pick 6 of the pool for a winner (9 for a loser) by a partial
//     Fisher–Yates: for i = 0…count−1, swap pool[i] with
//     pool[i + below(len(pool) − i)];
//  3. a winner gets its three winning symbols first, then the picks;
//  4. shuffle all nine: for i = 8…1, swap cells[i] with cells[below(i + 1)].
//
// below(n) is the same rejection draw as everywhere: a 4-byte value under
// the largest multiple of n that fits in 32 bits, mod n.
func TicketCells(serverSeed string, clientSeed string, prize TicketPrize, won bool) [9]byte {
	stream := newLabeledStream(serverSeed, clientSeed, "cells")

	pool := []byte{}
	for i := 0; i < len(ticketSymbols); i++ {
		if (won && ticketSymbols[i] == prize.Symbol) {
			continue
		}
		pool = append(pool, ticketSymbols[i], ticketSymbols[i])
	}

	picks := 9
	cells := []byte{}
	if (won) {
		picks = 6
		cells = append(cells, prize.Symbol, prize.Symbol, prize.Symbol)
	}

	for i := 0; i < picks; i++ {
		j := i + stream.below(len(pool)-i)
		pool[i], pool[j] = pool[j], pool[i]
	}
	cells = append(cells, pool[:picks]...)

	for i := 8; i > 0; i-- {
		j := stream.below(i + 1)
		cells[i], cells[j] = cells[j], cells[i]
	}

	result := [9]byte{}
	copy(result[:], cells)

	return result
}

// Ticket is a drawn ticket: its number, the cells and what it pays per
// unit of price (0 for a loser).
type Ticket struct {
	Number int
	Cells [9]byte
	Multiplier int64
	Symbol byte
}

func DrawTicket(serverSeed string, clientSeed string) Ticket {
	number := TicketNumber(serverSeed, clientSeed)
	prize, won := TicketPrizeFor(number)

	ticket := Ticket{Number: number, Cells: TicketCells(serverSeed, clientSeed, prize, won)}
	if (won) {
		ticket.Multiplier = prize.Multiplier
		ticket.Symbol = prize.Symbol
	}

	return ticket
}
