package model

import "time"

// CasinoAccount is a player's casino balance — one row per user, created
// on the first credit. Balance must only ever change together with a
// CasinoLedgerEntry, in one transaction (see repository/casino.go), so it
// always equals the sum of that user's ledger amounts.
//
// The CHECK is the last line of defense against overdraft: debits are
// already conditional (balance >= amount), but should any code path get it
// wrong, the database refuses rather than letting a balance go negative.
type CasinoAccount struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	Balance int64 `gorm:"not null;default:0;check:chk_casino_accounts_balance_non_negative,balance >= 0"`
	Updated time.Time `gorm:"autoUpdateTime"`
}

const (
	CasinoKindBattle = "battle"
	// CasinoKindBattleTopUp — the rest of a battle reward, credited when
	// the pre-battle profile arrived after the report did.
	CasinoKindBattleTopUp = "battle_top_up"
	CasinoKindWelcomeBonus = "welcome_bonus"
	// CasinoKindActivity + ":work" / ":walk" — money from a forwarded
	// activity message; with ":x2" when it was the fraction's doubled one.
	CasinoKindActivity = "activity"
)

// CasinoLedgerEntry is one movement of casino money, append-only: never
// updated or deleted. Amount is signed (+ credit, − debit).
//
// IdempotencyKey makes every operation happen at most once: a battle
// reward is keyed by user and battle date, so a report forwarded twice —
// even concurrently — is paid once.
type CasinoLedgerEntry struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_ledger_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	Amount int64 `gorm:"not null"`
	BalanceAfter int64 `gorm:"not null"`
	Kind string `gorm:"not null;size:32"`
	// RefId points at what caused the entry — for battle kinds, the report.
	RefId *uint `gorm:"null"`
	IdempotencyKey string `gorm:"not null;size:128;uniqueIndex"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_ledger_user_created,priority:2"`
}

const (
	CasinoKindRouletteBet = "roulette_bet"
	CasinoKindRouletteWin = "roulette_win"
)

// CasinoRouletteSeed is the player's pending server seed — the one their
// next spin will use. Only its hash is ever shown before that spin; the
// spin reveals it and replaces it with a fresh one, in one transaction.
// It is replaced nowhere else, so a failed spin can't reroll the result.
type CasinoRouletteSeed struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64"`
	Created time.Time `gorm:"autoCreateTime"`
}

// CasinoRouletteSpin is one played spin with everything needed to verify
// it: the revealed server seed, the hash shown before the bet and the
// player's client seed. Each server seed is used exactly once (unique
// hash), which also makes a double-submitted spin a replay, not a second
// spin.
type CasinoRouletteSpin struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_roulette_spins_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64;uniqueIndex"`
	ClientSeed string `gorm:"not null;size:256"`
	Number int `gorm:"not null"`
	// Bets is the normalized []casino.RouletteBet as JSON.
	Bets string `gorm:"not null;type:text"`
	Stake int64 `gorm:"not null"`
	Payout int64 `gorm:"not null"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_roulette_spins_user_created,priority:2"`
}

const (
	CasinoKindSlotsBet = "slots_bet"
	CasinoKindSlotsWin = "slots_win"
)

// CasinoSlotsSeed is the slots' pending server seed — kept apart from the
// roulette's, so spinning one game never invalidates the other's page.
type CasinoSlotsSeed struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64"`
	Created time.Time `gorm:"autoCreateTime"`
}

// CasinoSlotsSpin is one played slots spin, verifiable like a roulette
// spin. Stops are the three reel positions, "14,6,18".
type CasinoSlotsSpin struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_slots_spins_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64;uniqueIndex"`
	ClientSeed string `gorm:"not null;size:256"`
	Stops string `gorm:"not null;size:16"`
	LineBet int64 `gorm:"not null"`
	// Lines played (1–5); spins from before the choice existed played 5.
	Lines int `gorm:"not null;default:5"`
	Stake int64 `gorm:"not null"`
	Payout int64 `gorm:"not null"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_slots_spins_user_created,priority:2"`
}

const (
	CasinoKindLotteryBet = "lottery_bet"
	CasinoKindLotteryWin = "lottery_win"
)

// CasinoLotterySeed is the instant lottery's pending server seed.
type CasinoLotterySeed struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64"`
	Created time.Time `gorm:"autoCreateTime"`
}

// CasinoLotteryTicket is one bought ticket, verifiable like a spin.
// Cells are the nine symbols, row by row ("CJXBBBDZZ"). Tickets bought
// together share the server seed; BatchIndex is the ticket's place in
// that purchase (0…5), and it's drawn with
// casino.TicketClientSeed(ClientSeed, BatchIndex).
type CasinoLotteryTicket struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_lottery_tickets_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64;uniqueIndex:idx_casino_lottery_tickets_seed_index,priority:1"`
	BatchIndex int `gorm:"not null;default:0;uniqueIndex:idx_casino_lottery_tickets_seed_index,priority:2"`
	ClientSeed string `gorm:"not null;size:256"`
	Number int `gorm:"not null"`
	Cells string `gorm:"not null;size:9"`
	Price int64 `gorm:"not null"`
	Payout int64 `gorm:"not null"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_lottery_tickets_user_created,priority:2"`
}

// Crypto desk ledger kinds carry the coin: "crypto_buy:BTC", "crypto_sell:TON".
const (
	CasinoKindCryptoBuy = "crypto_buy"
	CasinoKindCryptoSell = "crypto_sell"
)

// CasinoCryptoHolding is how many units (10^-8 of a coin) of one coin a
// player holds. Like the money balance, it only changes together with a
// CasinoCryptoTrade, in one transaction, and the CHECK keeps it from ever
// going negative.
type CasinoCryptoHolding struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	Symbol string `gorm:"primaryKey;size:8;index:idx_casino_crypto_holdings_symbol_units,priority:1"`
	Units int64 `gorm:"not null;default:0;check:chk_casino_crypto_holdings_units_non_negative,units >= 0;index:idx_casino_crypto_holdings_symbol_units,priority:2"`
	Updated time.Time `gorm:"autoUpdateTime"`
}

// CasinoCryptoTrade is one swap of money for coins (Side "buy") or back
// ("sell") at Price, the USD spot price as the feed wrote it. RequestId,
// unique per player, makes a repeated request replay the trade instead of
// making a second one.
type CasinoCryptoTrade struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_crypto_trades_user_created,priority:1;uniqueIndex:idx_casino_crypto_trades_request,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	RequestId string `gorm:"not null;size:64;uniqueIndex:idx_casino_crypto_trades_request,priority:2"`
	Symbol string `gorm:"not null;size:8"`
	Side string `gorm:"not null;size:4"`
	Money int64 `gorm:"not null"`
	Units int64 `gorm:"not null"`
	Price string `gorm:"not null;size:32"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_crypto_trades_user_created,priority:2"`
}

// Leveraged position ledger kinds carry the coin: "leverage_open:BTC".
const (
	CasinoKindLeverageOpen = "leverage_open"
	CasinoKindLeverageClose = "leverage_close"
)

const (
	LeverageStatusOpen = "open"
	LeverageStatusClosed = "closed"
	LeverageStatusLiquidated = "liquidated"
)

// CasinoLeveragePosition is one leveraged crypto position (see
// casino.LeveragePosition for the rules). Opening debits Margin + OpenFee;
// closing or liquidating credits Payout (0 when liquidated). RequestId,
// unique per player, makes a repeated open request replay the position.
type CasinoLeveragePosition struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_leverage_user_status,priority:1;uniqueIndex:idx_casino_leverage_request,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	RequestId string `gorm:"not null;size:64;uniqueIndex:idx_casino_leverage_request,priority:2"`
	Symbol string `gorm:"not null;size:8"`
	Side string `gorm:"not null;size:5"`
	Leverage int `gorm:"not null"`
	Margin int64 `gorm:"not null"`
	Notional int64 `gorm:"not null"`
	EntryPrice string `gorm:"not null;size:32"`
	OpenFee int64 `gorm:"not null"`
	Status string `gorm:"not null;size:10;index:idx_casino_leverage_user_status,priority:2;index:idx_casino_leverage_status"`
	ExitPrice string `gorm:"not null;size:32;default:''"`
	Funding int64 `gorm:"not null;default:0"`
	CloseFee int64 `gorm:"not null;default:0"`
	Payout int64 `gorm:"not null;default:0"`
	Opened time.Time `gorm:"autoCreateTime"`
	Closed *time.Time `gorm:"null;index:idx_casino_leverage_closed"`
}

// Net is what the position made or lost in the end, fees included.
func (p CasinoLeveragePosition) Net() int64 {
	return p.Payout - p.Margin - p.OpenFee
}

const (
	CasinoKindBingoBet = "bingo_bet"
	CasinoKindBingoWin = "bingo_win"
)

// CasinoBingoSeed is bingo's pending server seed.
type CasinoBingoSeed struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64"`
	Created time.Time `gorm:"autoCreateTime"`
}

// CasinoBingoGame is one bingo purchase: Cards cards at Price each, all on
// the same balls. Balls are in draw order ("12,5,…"); Lines is each
// card's number of complete lines ("2,0,1"). The cards themselves follow
// from the seeds (casino.BingoCardFor), so they aren't stored.
type CasinoBingoGame struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_bingo_games_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	ServerSeed string `gorm:"not null;size:64"`
	ServerSeedHash string `gorm:"not null;size:64;uniqueIndex"`
	ClientSeed string `gorm:"not null;size:256"`
	Cards int `gorm:"not null"`
	Price int64 `gorm:"not null"`
	Balls string `gorm:"not null;size:128"`
	Lines string `gorm:"not null;size:32"`
	Stake int64 `gorm:"not null"`
	Payout int64 `gorm:"not null"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_bingo_games_user_created,priority:2"`
}

// Binary option ledger kinds carry the coin: "option_bet:BTC".
const (
	CasinoKindOptionBet = "option_bet"
	CasinoKindOptionWin = "option_win"
	CasinoKindOptionRefund = "option_refund"
)

const (
	OptionStatusOpen = "open"
	OptionStatusWon = "won"
	OptionStatusLost = "lost"
	OptionStatusRefunded = "refunded"
)

// CasinoOptionTick is a spot price at a tick of the option round grid
// (casino.OptionRoundEvery) that some bet starts or finishes on — kept
// only for those, so every bet can be checked against the prices it was
// decided by.
type CasinoOptionTick struct {
	Id uint `gorm:"primaryKey"`
	Symbol string `gorm:"not null;size:8;uniqueIndex:idx_casino_option_ticks_symbol_at,priority:1"`
	At time.Time `gorm:"not null;uniqueIndex:idx_casino_option_ticks_symbol_at,priority:2"`
	Price string `gorm:"not null;size:32"`
	Created time.Time `gorm:"autoCreateTime"`
}

// CasinoOptionBet is one binary option bet (see casino/option.go): Stake
// on the price of Symbol being above Upper (Side "up") or below Lower
// ("down") at FinishAt, the fork of the round started at StartAt from
// StartPrice. Placing debits Stake; a win credits Payout (2 × Stake), a
// refund the Stake back. RequestId, unique per player, makes a repeated
// request replay the bet.
type CasinoOptionBet struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_option_bets_user_created,priority:1;uniqueIndex:idx_casino_option_bets_request,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	RequestId string `gorm:"not null;size:64;uniqueIndex:idx_casino_option_bets_request,priority:2"`
	Symbol string `gorm:"not null;size:8"`
	Side string `gorm:"not null;size:4"`
	Stake int64 `gorm:"not null"`
	StartAt time.Time `gorm:"not null"`
	FinishAt time.Time `gorm:"not null;index:idx_casino_option_bets_status_finish,priority:2"`
	StartPrice string `gorm:"not null;size:32"`
	Upper string `gorm:"not null;size:32"`
	Lower string `gorm:"not null;size:32"`
	Status string `gorm:"not null;size:10;index:idx_casino_option_bets_status_finish,priority:1"`
	FinishPrice string `gorm:"not null;size:32;default:''"`
	// FinishTickAt: the tick it was settled by — its finish, or the first
	// tick after with a price, if the finish had none.
	FinishTickAt *time.Time `gorm:"null"`
	Payout int64 `gorm:"not null;default:0"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_option_bets_user_created,priority:2"`
	Settled *time.Time `gorm:"null;index:idx_casino_option_bets_settled"`
}
