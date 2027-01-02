// Database tests: they need a real (throwaway!) Postgres and are skipped
// without one. The schema is migrated on start, and each test works with
// its own freshly created users.
//
//	TEST_DATABASE_DSN="host=localhost user=postgres dbname=jiqiren_test sslmode=disable" go test ./tests/
package tests

import (
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
	"jiqiren/bot/scheduler"
)

var msk = time.FixedZone("MSK", 3*60*60)

// battleDate is a report's date; now is shortly after that battle, so
// it's the last one.
var (
	battleDate = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	now = time.Date(2026, 12, 30, 19, 0, 0, 0, msk)
	preBattle = time.Date(2026, 12, 30, 17, 30, 0, 0, msk)
)

var nextVkId atomic.Int64

func TestMain(m *testing.M) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if (dsn == "") {
		fmt.Println("tests: TEST_DATABASE_DSN not set, skipping database tests")
		os.Exit(0)
	}

	database.InitWithDsn(dsn)
	nextVkId.Store(time.Now().UnixNano() % 1_000_000_000)
	os.Exit(m.Run())
}

func newUser(t *testing.T) model.User {
	t.Helper()
	user := model.User{VkId: uint(nextVkId.Add(1))}
	if err := database.GetDb().Create(&user).Error; (err != nil) {
		t.Fatal(err)
	}

	return user
}

func newReport(user model.User, date time.Time, reward uint) *model.Report {
	return &model.Report{
		UserId: user.Id,
		BattleDate: &date,
		IsSuccess: true,
		RewardMoney: reward,
		RewardExperience: 50,
		MessageDate: date.Add(15 * time.Hour),
	}
}

func newProfile(t *testing.T, user model.User, messageDate time.Time) {
	t.Helper()
	if err := createProfile(user, messageDate); (err != nil) {
		t.Fatal(err)
	}
}

func createProfile(user model.User, messageDate time.Time) error {
	var fraction model.Fraction
	if err := database.GetDb().First(&fraction).Error; (err != nil) {
		return err
	}

	profile := model.Profile{UserId: user.Id, FractionId: fraction.Id, Username: "Testoviy Igrok", MessageDate: messageDate}
	return database.GetDb().Create(&profile).Error
}

// assertLedgerMatches checks the core invariant: the balance is exactly
// the sum of the user's ledger, and equals want.
func assertLedgerMatches(t *testing.T, user model.User, want int64) {
	t.Helper()
	balance, err := repository.CasinoBalance(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}

	var sum int64
	if err := database.GetDb().Model(&model.CasinoLedgerEntry{}).Where("user_id = ?", user.Id).
		Select("COALESCE(SUM(amount), 0)").Scan(&sum).Error; (err != nil) {
		t.Fatal(err)
	}

	if (balance != sum) {
		t.Fatalf("balance %d != ledger sum %d", balance, sum)
	}
	if (balance != want) {
		t.Fatalf("balance = %d, want %d", balance, want)
	}
}

func TestReportWithProfilePaysInFull(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)

	stored, credit, err := repository.StoreReport(newReport(user, battleDate, 1000), now)
	if (err != nil || !stored) {
		t.Fatalf("stored = %v, err = %v", stored, err)
	}
	if (credit == nil || credit.Amount != 1000 || !credit.HasProfile) {
		t.Fatalf("credit = %+v", credit)
	}

	assertLedgerMatches(t, user, 1000)
}

func TestReportWithoutProfilePaysHalfThenTopsUp(t *testing.T) {
	user := newUser(t)

	_, credit, err := repository.StoreReport(newReport(user, battleDate, 1001), now)
	if (err != nil || credit == nil || credit.Amount != 500 || credit.HasProfile) {
		t.Fatalf("credit = %+v, err = %v", credit, err)
	}
	assertLedgerMatches(t, user, 500)

	// A profile sent after the battle doesn't count as the pre-battle one.
	newProfile(t, user, now)
	if topUp, err := repository.TopUpCasinoBattleReward(user.Id, now); (err != nil || topUp != 0) {
		t.Fatalf("post-battle profile: top-up = %d, err = %v", topUp, err)
	}

	newProfile(t, user, preBattle)
	topUp, err := repository.TopUpCasinoBattleReward(user.Id, now)
	if (err != nil || topUp != 501) {
		t.Fatalf("top-up = %d, err = %v, want 501", topUp, err)
	}
	assertLedgerMatches(t, user, 1001)

	// Another pre-battle profile changes nothing: it's paid in full.
	newProfile(t, user, preBattle.Add(time.Minute))
	if topUp, err := repository.TopUpCasinoBattleReward(user.Id, now); (err != nil || topUp != 0) {
		t.Fatalf("second top-up = %d, err = %v", topUp, err)
	}
	assertLedgerMatches(t, user, 1001)
}

func TestReportOfAnEarlierBattleIsNotCredited(t *testing.T) {
	user := newUser(t)
	earlier := battleDate.AddDate(0, 0, -1)
	newProfile(t, user, earlier.Add(14*time.Hour))

	stored, credit, err := repository.StoreReport(newReport(user, earlier, 1000), now)
	if (err != nil || !stored || credit != nil) {
		t.Fatalf("stored = %v, credit = %+v, err = %v", stored, credit, err)
	}
	assertLedgerMatches(t, user, 0)
}

func TestConcurrentDuplicateReportsPayOnce(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)

	const copies = 10
	var stored atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < copies; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, _, err := repository.StoreReport(newReport(user, battleDate, 700), now)
			if (err != nil) {
				t.Error(err)
			}
			if (ok) {
				stored.Add(1)
			}
		}()
	}
	wg.Wait()

	if (stored.Load() != 1) {
		t.Fatalf("stored %d copies, want 1", stored.Load())
	}
	var reports int64
	database.GetDb().Model(&model.Report{}).Where("user_id = ?", user.Id).Count(&reports)
	if (reports != 1) {
		t.Fatalf("%d reports in the table, want 1", reports)
	}
	assertLedgerMatches(t, user, 700)
}

// A report and a late pre-battle profile arriving at the same time must
// add up to the full reward, whichever wins the lock.
func TestConcurrentReportAndProfilePayInFull(t *testing.T) {
	for i := 0; i < 20; i++ {
		user := newUser(t)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, _, err := repository.StoreReport(newReport(user, battleDate, 900), now); (err != nil) {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := createProfile(user, preBattle); (err != nil) {
				t.Error(err)
				return
			}
			if _, err := repository.TopUpCasinoBattleReward(user.Id, now); (err != nil) {
				t.Error(err)
			}
		}()
		wg.Wait()

		assertLedgerMatches(t, user, 900)
	}
}

func TestConcurrentDebitsNeverOverdraw(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)
	if _, _, err := repository.StoreReport(newReport(user, battleDate, 1000), now); (err != nil) {
		t.Fatal(err)
	}

	const attempts = 50
	var succeeded, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := repository.CasinoDebit(user.Id, 100, "bet", nil, fmt.Sprintf("test-bet:%d:%d", user.Id, i))
			switch {
			case (err == nil):
				succeeded.Add(1)
			case errors.Is(err, repository.ErrInsufficientFunds):
				refused.Add(1)
			default:
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	if (succeeded.Load() != 10 || refused.Load() != attempts-10) {
		t.Fatalf("succeeded %d, refused %d; want 10 and %d", succeeded.Load(), refused.Load(), attempts-10)
	}
	assertLedgerMatches(t, user, 0)
}

func TestRepeatedDebitKeyAppliesOnce(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)
	if _, _, err := repository.StoreReport(newReport(user, battleDate, 1000), now); (err != nil) {
		t.Fatal(err)
	}

	key := fmt.Sprintf("test-spin:%d", user.Id)
	var wg sync.WaitGroup
	var succeeded, duplicates atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repository.CasinoDebit(user.Id, 100, "bet", nil, key)
			switch {
			case (err == nil):
				succeeded.Add(1)
			case errors.Is(err, repository.ErrDuplicateOperation):
				duplicates.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	if (succeeded.Load() != 1 || duplicates.Load() != 9) {
		t.Fatalf("succeeded %d, duplicates %d; want 1 and 9", succeeded.Load(), duplicates.Load())
	}
	assertLedgerMatches(t, user, 900)
}

func TestDebitWithoutAccountIsRefused(t *testing.T) {
	user := newUser(t)
	if _, err := repository.CasinoDebit(user.Id, 1, "bet", nil, fmt.Sprintf("test-bet:%d", user.Id)); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	assertLedgerMatches(t, user, 0)
}

func TestDatabaseRefusesNegativeBalance(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)
	if _, _, err := repository.StoreReport(newReport(user, battleDate, 100), now); (err != nil) {
		t.Fatal(err)
	}

	err := database.GetDb().Exec("UPDATE casino_accounts SET balance = balance - 101 WHERE user_id = ?", user.Id).Error
	if (err == nil) {
		t.Fatal("the CHECK constraint let the balance go negative")
	}
	assertLedgerMatches(t, user, 100)
}

// Sanity check that the fixture times mean what the tests assume.
func TestFixtureIsTheLastBattle(t *testing.T) {
	if (!casino.IsLastBattle(battleDate, now)) {
		t.Fatal("battleDate is not the last battle at now")
	}
}

func TestRestoringPreBattleProfileTopsUp(t *testing.T) {
	user := newUser(t)
	var fraction model.Fraction
	if err := database.GetDb().First(&fraction).Error; (err != nil) {
		t.Fatal(err)
	}
	hiddenProfile := func(messageDate time.Time) *model.Profile {
		profile := model.Profile{UserId: user.Id, FractionId: fraction.Id, Username: "Testoviy Igrok", MessageDate: messageDate, Hidden: true}
		if err := database.GetDb().Create(&profile).Error; (err != nil) {
			t.Fatal(err)
		}
		return &profile
	}

	afterBattle := hiddenProfile(now)
	beforeBattle := hiddenProfile(preBattle)

	// The only pre-battle profile is hidden, so the report pays half.
	_, credit, err := repository.StoreReport(newReport(user, battleDate, 801), now)
	if (err != nil || credit == nil || credit.Amount != 400 || credit.HasProfile) {
		t.Fatalf("credit = %+v, err = %v", credit, err)
	}

	// Restoring a post-battle profile doesn't make it a pre-battle one.
	if err := repository.RestoreProfile(afterBattle, now); (err != nil) {
		t.Fatal(err)
	}
	assertLedgerMatches(t, user, 400)

	if err := repository.RestoreProfile(beforeBattle, now); (err != nil) {
		t.Fatal(err)
	}
	assertLedgerMatches(t, user, 801)

	// Hiding and restoring it again pays nothing more.
	if err := repository.SetProfileHidden(beforeBattle, true); (err != nil) {
		t.Fatal(err)
	}
	if err := repository.RestoreProfile(beforeBattle, now); (err != nil) {
		t.Fatal(err)
	}
	assertLedgerMatches(t, user, 801)
}

func TestCasinoLedgerIsNewestFirstAndPaged(t *testing.T) {
	user := newUser(t)
	_, _, err := repository.StoreReport(newReport(user, battleDate, 1000), now)
	if (err != nil) {
		t.Fatal(err)
	}
	newProfile(t, user, preBattle)
	if _, err := repository.TopUpCasinoBattleReward(user.Id, now); (err != nil) {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := repository.CasinoDebit(user.Id, 10, "bet", nil, fmt.Sprintf("test-page:%d:%d", user.Id, i)); (err != nil) {
			t.Fatal(err)
		}
	}

	entries, total, err := repository.FindCasinoLedger(user.Id, 0, 2)
	if (err != nil || total != 5 || len(entries) != 2) {
		t.Fatalf("total = %d, page = %d entries, err = %v", total, len(entries), err)
	}
	if (entries[0].BalanceAfter != 970 || entries[1].BalanceAfter != 980) {
		t.Fatalf("first page = %+v, want the newest debits", entries)
	}

	last, _, err := repository.FindCasinoLedger(user.Id, 4, 2)
	if (err != nil || len(last) != 1 || last[0].Kind != model.CasinoKindBattle || last[0].Amount != 500) {
		t.Fatalf("last page = %+v, err = %v; want the half-paid battle", last, err)
	}
}

func fundedUser(t *testing.T, amount uint) model.User {
	t.Helper()
	user := newUser(t)
	newProfile(t, user, preBattle)
	if _, _, err := repository.StoreReport(newReport(user, battleDate, amount), now); (err != nil) {
		t.Fatal(err)
	}

	return user
}

func TestRouletteSpinIsVerifiableAndSettled(t *testing.T) {
	user := fundedUser(t, 1000)

	shown, err := repository.PendingRouletteSeedHash(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}
	again, _ := repository.PendingRouletteSeedHash(user.Id)
	if (again != shown) {
		t.Fatal("the pending seed must stay put until it is spun")
	}

	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetRed, Amount: 100}, {Kind: casino.BetNumber, Number: 7, Amount: 10}})
	result, err := repository.SpinRoulette(user.Id, shown, "my seed", bets, stake)
	if (err != nil) {
		t.Fatal(err)
	}

	spin := result.Spin
	if (casino.ServerSeedHash(spin.ServerSeed) != shown || spin.ServerSeedHash != shown) {
		t.Fatal("the revealed seed must match the hash shown before the bet")
	}
	if (spin.Number != casino.SpinNumber(spin.ServerSeed, "my seed")) {
		t.Fatal("the number must follow from the seeds")
	}
	if (spin.Payout != casino.RoulettePayout(bets, spin.Number)) {
		t.Fatal("payout")
	}
	if (result.NextSeedHash == shown || result.NextSeedHash == "") {
		t.Fatal("a spin must replace the pending seed")
	}
	assertLedgerMatches(t, user, 1000-110+spin.Payout)
}

func TestRouletteRefusalKeepsTheSeed(t *testing.T) {
	user := fundedUser(t, 100)
	shown, _ := repository.PendingRouletteSeedHash(user.Id)

	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetBlack, Amount: 101}})
	if _, err := repository.SpinRoulette(user.Id, shown, "seed", bets, stake); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}

	// No reroll: the refused spin left the seed — and so the number — as is.
	if after, _ := repository.PendingRouletteSeedHash(user.Id); (after != shown) {
		t.Fatal("a refused spin must not replace the seed")
	}
	var spins int64
	database.GetDb().Model(&model.CasinoRouletteSpin{}).Where("user_id = ?", user.Id).Count(&spins)
	if (spins != 0) {
		t.Fatal("a refused spin must leave no record")
	}
	assertLedgerMatches(t, user, 100)

}

func TestRouletteStaleHashIsRefused(t *testing.T) {
	user := fundedUser(t, 100)
	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetRed, Amount: 1}})
	if _, err := repository.SpinRoulette(user.Id, strings.Repeat("0", 64), "seed", bets, stake); (!errors.Is(err, repository.ErrRouletteSeedChanged)) {
		t.Fatalf("err = %v, want ErrRouletteSeedChanged", err)
	}
	assertLedgerMatches(t, user, 100)
}

// A double-clicked spin (same shown hash, sent concurrently) is played once;
// the repeats get that same spin back.
func TestConcurrentRepeatedSpinPlaysOnce(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingRouletteSeedHash(user.Id)
	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetBlack, Amount: 100}})

	const copies = 8
	ids := make(chan uint, copies)
	var wg sync.WaitGroup
	for i := 0; i < copies; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := repository.SpinRoulette(user.Id, shown, "seed", bets, stake)
			if (err != nil) {
				t.Error(err)
				return
			}
			ids <- result.Spin.Id
		}()
	}
	wg.Wait()
	close(ids)

	distinct := map[uint]bool{}
	for id := range ids {
		distinct[id] = true
	}
	if (len(distinct) != 1) {
		t.Fatalf("%d distinct spins, want 1", len(distinct))
	}

	spins, _ := repository.FindRouletteSpins(user.Id, 10)
	if (len(spins) != 1) {
		t.Fatalf("%d spins stored", len(spins))
	}
	assertLedgerMatches(t, user, 1000-100+spins[0].Payout)
}

// Spins racing from several tabs, each on whatever seed it last saw: none
// may overdraw, every stored spin uses its own seed.
func TestConcurrentSpinsNeverOverdraw(t *testing.T) {
	user := fundedUser(t, 300)
	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetNumber, Number: 36, Amount: 100}})

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for attempt := 0; attempt < 5; attempt++ {
				shown, err := repository.PendingRouletteSeedHash(user.Id)
				if (err != nil) {
					t.Error(err)
					return
				}
				_, err = repository.SpinRoulette(user.Id, shown, "seed", bets, stake)
				if (err == nil || errors.Is(err, repository.ErrInsufficientFunds)) {
					return
				}
				if (!errors.Is(err, repository.ErrRouletteSeedChanged)) {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()

	spins, _ := repository.FindRouletteSpins(user.Id, 100)
	var payouts int64
	hashes := map[string]bool{}
	for _, spin := range spins {
		payouts += spin.Payout
		hashes[spin.ServerSeedHash] = true
		if (spin.Number != casino.SpinNumber(spin.ServerSeed, spin.ClientSeed)) {
			t.Fatal("spin does not follow from its seeds")
		}
	}
	if (len(hashes) != len(spins)) {
		t.Fatal("a server seed was used twice")
	}
	balance, _ := repository.CasinoBalance(user.Id)
	if (balance < 0 || balance != 300-int64(len(spins))*100+payouts) {
		t.Fatalf("balance %d after %d spins paying %d", balance, len(spins), payouts)
	}
	assertLedgerMatches(t, user, balance)
}

// The casino opened in several tabs at once: the welcome bonus is still
// credited once, and never again on later visits.
func TestWelcomeBonusIsGrantedOnce(t *testing.T) {
	user := fundedUser(t, 300)

	var granted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := repository.GrantCasinoWelcomeBonus(user.Id)
			if (err != nil) {
				t.Error(err)
			}
			if (ok) {
				granted.Add(1)
			}
		}()
	}
	wg.Wait()

	if (granted.Load() != 1) {
		t.Fatalf("granted %d times, want 1", granted.Load())
	}
	if ok, err := repository.GrantCasinoWelcomeBonus(user.Id); (ok || err != nil) {
		t.Fatalf("a later visit: granted = %v, err = %v", ok, err)
	}
	assertLedgerMatches(t, user, 300+casino.WelcomeBonus)
}

func TestWelcomeBonusOpensAnAccount(t *testing.T) {
	user := newUser(t)
	if ok, err := repository.GrantCasinoWelcomeBonus(user.Id); (!ok || err != nil) {
		t.Fatalf("granted = %v, err = %v", ok, err)
	}
	assertLedgerMatches(t, user, casino.WelcomeBonus)
}

// A report stored before the casino existed (no battle entry in the
// ledger) must not be paid by the next profile — the bug where any fresh
// profile paid the whole last battle.
func TestProfileDoesNotPayAReportTheCasinoNeverCredited(t *testing.T) {
	user := newUser(t)
	newProfile(t, user, preBattle)
	if err := database.GetDb().Create(newReport(user, battleDate, 1000)).Error; (err != nil) {
		t.Fatal(err)
	}

	// A fresh profile the next morning, before the next battle.
	newProfile(t, user, now.Add(15*time.Hour))
	if topUp, err := repository.TopUpCasinoBattleReward(user.Id, now.Add(15*time.Hour)); (err != nil || topUp != 0) {
		t.Fatalf("top-up = %d, err = %v, want nothing", topUp, err)
	}
	assertLedgerMatches(t, user, 0)
}

// A report paid in full leaves nothing to top up, whatever comes next.
func TestProfileAfterAFullPaymentPaysNothing(t *testing.T) {
	user := fundedUser(t, 1000)
	newProfile(t, user, now.Add(15*time.Hour))
	if topUp, err := repository.TopUpCasinoBattleReward(user.Id, now.Add(15*time.Hour)); (err != nil || topUp != 0) {
		t.Fatalf("top-up = %d, err = %v", topUp, err)
	}
	assertLedgerMatches(t, user, 1000)
}

func TestSlotsSpinIsVerifiableAndSettled(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, err := repository.PendingSlotsSeedHash(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}
	rouletteHash, _ := repository.PendingRouletteSeedHash(user.Id)
	if (rouletteHash == shown) {
		t.Fatal("slots and roulette must have their own seeds")
	}

	result, err := repository.SpinSlots(user.Id, shown, "my seed", 10, 5)
	if (err != nil) {
		t.Fatal(err)
	}
	spin := result.Spin
	stops := casino.SlotsStops(spin.ServerSeed, "my seed")
	if (casino.ServerSeedHash(spin.ServerSeed) != shown || spin.Stops != repository.FormatSlotsStops(stops)) {
		t.Fatal("the revealed seed must match the shown hash and give the stored stops")
	}
	if (spin.Stake != 50 || spin.Lines != 5 || spin.Payout != casino.SlotsPayout(casino.SlotsWindow(stops), 10, 5)) {
		t.Fatalf("stake %d, payout %d", spin.Stake, spin.Payout)
	}
	if (result.NextSeedHash == shown) {
		t.Fatal("a spin must replace the pending seed")
	}
	if after, _ := repository.PendingRouletteSeedHash(user.Id); (after != rouletteHash) {
		t.Fatal("a slots spin must not touch the roulette seed")
	}
	assertLedgerMatches(t, user, 1000-50+spin.Payout)

	// The roulette refuses a slots hash.
	bets, stake, _ := casino.NormalizeBets([]casino.RouletteBet{{Kind: casino.BetRed, Amount: 1}})
	if _, err := repository.SpinRoulette(user.Id, result.NextSeedHash, "seed", bets, stake); (!errors.Is(err, repository.ErrSeedChanged)) {
		t.Fatalf("roulette on a slots hash: err = %v", err)
	}
}

func TestSlotsRefusalKeepsTheSeed(t *testing.T) {
	user := fundedUser(t, 49)
	shown, _ := repository.PendingSlotsSeedHash(user.Id)
	if _, err := repository.SpinSlots(user.Id, shown, "seed", 10, 5); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if after, _ := repository.PendingSlotsSeedHash(user.Id); (after != shown) {
		t.Fatal("a refused spin must not replace the seed")
	}
	assertLedgerMatches(t, user, 49)
}

func TestConcurrentRepeatedSlotsSpinPlaysOnce(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingSlotsSeedHash(user.Id)

	ids := make(chan uint, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := repository.SpinSlots(user.Id, shown, "seed", 20, 5)
			if (err != nil) {
				t.Error(err)
				return
			}
			ids <- result.Spin.Id
		}()
	}
	wg.Wait()
	close(ids)

	distinct := map[uint]bool{}
	for id := range ids {
		distinct[id] = true
	}
	spins, _ := repository.FindSlotsSpins(user.Id, 10)
	if (len(distinct) != 1 || len(spins) != 1) {
		t.Fatalf("%d distinct results, %d stored spins; want 1 and 1", len(distinct), len(spins))
	}
	assertLedgerMatches(t, user, 1000-100+spins[0].Payout)
}

func TestConcurrentSlotsSpinsNeverOverdraw(t *testing.T) {
	user := fundedUser(t, 250)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for attempt := 0; attempt < 5; attempt++ {
				shown, err := repository.PendingSlotsSeedHash(user.Id)
				if (err != nil) {
					t.Error(err)
					return
				}
				_, err = repository.SpinSlots(user.Id, shown, "seed", 10, 5)
				if (err == nil || errors.Is(err, repository.ErrInsufficientFunds)) {
					return
				}
				if (!errors.Is(err, repository.ErrSeedChanged)) {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()

	spins, _ := repository.FindSlotsSpins(user.Id, 100)
	var payouts int64
	for _, spin := range spins {
		payouts += spin.Payout
	}
	balance, _ := repository.CasinoBalance(user.Id)
	if (balance < 0 || balance != 250-int64(len(spins))*50+payouts) {
		t.Fatalf("balance %d after %d spins paying %d", balance, len(spins), payouts)
	}
	assertLedgerMatches(t, user, balance)
}

func TestLotteryTicketIsVerifiableAndSettled(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, err := repository.PendingLotterySeedHash(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}
	slotsHash, _ := repository.PendingSlotsSeedHash(user.Id)
	if (slotsHash == shown) {
		t.Fatal("the lottery must have its own seed")
	}

	result, err := repository.BuyLotteryTickets(user.Id, shown, "my seed", 100, 1)
	if (err != nil) {
		t.Fatal(err)
	}
	ticket := result.Tickets[0]
	drawn := casino.DrawTicket(ticket.ServerSeed, "my seed")
	if (casino.ServerSeedHash(ticket.ServerSeed) != shown || ticket.Number != drawn.Number || ticket.Cells != string(drawn.Cells[:])) {
		t.Fatal("the revealed seed must match the shown hash and give the stored ticket")
	}
	if (ticket.Price != 100 || ticket.Payout != drawn.Multiplier*100) {
		t.Fatalf("price %d, payout %d", ticket.Price, ticket.Payout)
	}
	if (result.NextSeedHash == shown) {
		t.Fatal("a purchase must replace the pending seed")
	}
	if after, _ := repository.PendingSlotsSeedHash(user.Id); (after != slotsHash) {
		t.Fatal("a ticket must not touch the slots seed")
	}
	assertLedgerMatches(t, user, 1000-100+ticket.Payout)
}

func TestLotteryRefusalKeepsTheSeed(t *testing.T) {
	user := fundedUser(t, 99)
	shown, _ := repository.PendingLotterySeedHash(user.Id)
	if _, err := repository.BuyLotteryTickets(user.Id, shown, "seed", 100, 1); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if after, _ := repository.PendingLotterySeedHash(user.Id); (after != shown) {
		t.Fatal("a refused purchase must not replace the seed")
	}
	if _, err := repository.BuyLotteryTickets(user.Id, strings.Repeat("0", 64), "seed", 1, 1); (!errors.Is(err, repository.ErrSeedChanged)) {
		t.Fatalf("stale hash: err = %v", err)
	}
	assertLedgerMatches(t, user, 99)
}

func TestConcurrentRepeatedTicketIsBoughtOnce(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingLotterySeedHash(user.Id)

	ids := make(chan uint, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := repository.BuyLotteryTickets(user.Id, shown, "seed", 50, 1)
			if (err != nil) {
				t.Error(err)
				return
			}
			ids <- result.Tickets[0].Id
		}()
	}
	wg.Wait()
	close(ids)

	distinct := map[uint]bool{}
	for id := range ids {
		distinct[id] = true
	}
	tickets, _ := repository.FindLotteryTickets(user.Id, 10)
	if (len(distinct) != 1 || len(tickets) != 1) {
		t.Fatalf("%d distinct results, %d stored tickets; want 1 and 1", len(distinct), len(tickets))
	}
	assertLedgerMatches(t, user, 1000-50+tickets[0].Payout)
}

func TestConcurrentTicketsNeverOverdraw(t *testing.T) {
	user := fundedUser(t, 230)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for attempt := 0; attempt < 5; attempt++ {
				shown, err := repository.PendingLotterySeedHash(user.Id)
				if (err != nil) {
					t.Error(err)
					return
				}
				_, err = repository.BuyLotteryTickets(user.Id, shown, "seed", 50, 1)
				if (err == nil || errors.Is(err, repository.ErrInsufficientFunds)) {
					return
				}
				if (!errors.Is(err, repository.ErrSeedChanged)) {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()

	tickets, _ := repository.FindLotteryTickets(user.Id, 100)
	var payouts int64
	for _, ticket := range tickets {
		payouts += ticket.Payout
	}
	balance, _ := repository.CasinoBalance(user.Id)
	if (balance < 0 || balance != 230-int64(len(tickets))*50+payouts) {
		t.Fatalf("balance %d after %d tickets paying %d", balance, len(tickets), payouts)
	}
	assertLedgerMatches(t, user, balance)
}

func namedFundedUser(t *testing.T, name string, amount uint) model.User {
	t.Helper()
	user := newUser(t)
	var fraction model.Fraction
	database.GetDb().First(&fraction)
	profile := model.Profile{UserId: user.Id, FractionId: fraction.Id, Username: name, Level: 27, Prestige: 1, MessageDate: preBattle}
	if err := database.GetDb().Create(&profile).Error; (err != nil) {
		t.Fatal(err)
	}
	if (amount > 0) {
		if _, _, err := repository.StoreReport(newReport(user, battleDate, amount), now); (err != nil) {
			t.Fatal(err)
		}
	}

	return user
}

func TestTopCasinoBalances(t *testing.T) {
	rich := namedFundedUser(t, "Bogach", 900_000_000)
	richer := namedFundedUser(t, "Oligarh", 950_000_000)
	broke := namedFundedUser(t, "Bankrot", 0)
	if _, err := repository.GrantCasinoWelcomeBonus(broke.Id); (err != nil) {
		t.Fatal(err)
	}
	if err := database.GetDb().Exec("UPDATE casino_accounts SET balance = 0 WHERE user_id = ?", broke.Id).Error; (err != nil) {
		t.Fatal(err)
	}

	// The richest of all, but in another fraction: hidden from this one.
	var fraction, other model.Fraction
	database.GetDb().First(&fraction)
	if err := database.GetDb().Where("id <> ?", fraction.Id).First(&other).Error; (err != nil) {
		other = model.Fraction{Name: "Chuzhaki", Code: "CZ", Icon: "🧿"}
		if err := database.GetDb().Create(&other).Error; (err != nil) {
			t.Fatal(err)
		}
	}
	stranger := namedFundedUser(t, "Chuzhoy", 990_000_000)
	if err := database.GetDb().Model(&model.Profile{}).Where("user_id = ?", stranger.Id).Update("fraction_id", other.Id).Error; (err != nil) {
		t.Fatal(err)
	}

	rows, err := repository.FindTopCasinoBalances(rich.Id, 100_000)
	if (err != nil) {
		t.Fatal(err)
	}
	positions := map[uint]int{}
	for i, row := range rows {
		if (row.Balance <= 0) {
			t.Fatalf("zero balance listed: %+v", row)
		}
		if (i > 0 && rows[i-1].Balance < row.Balance) {
			t.Fatal("balances must be in descending order")
		}
		positions[row.UserId] = i
		if (row.FractionIcon != fraction.Icon) {
			t.Fatalf("another fraction's balance listed: %+v", row)
		}
		if (row.UserId == richer.Id) {
			if (row.Username != "Oligarh" || row.Level != 27 || row.Prestige != 1 || row.FractionIcon != fraction.Icon || row.FractionIcon == "") {
				t.Fatalf("player = %+v", row.CasinoTopPlayer)
			}
		}
	}
	if _, listed := positions[broke.Id]; (listed) {
		t.Fatal("a zero balance must not be in the top")
	}
	if (positions[richer.Id] >= positions[rich.Id]) {
		t.Fatal("the richer player must come first")
	}

	// From the other fraction, only its own players.
	rows, err = repository.FindTopCasinoBalances(stranger.Id, 100_000)
	if (err != nil) {
		t.Fatal(err)
	}
	listed := false
	for _, row := range rows {
		if (row.UserId == rich.Id || row.UserId == richer.Id) {
			t.Fatal("the first fraction's balances must be hidden from the other")
		}
		listed = listed || row.UserId == stranger.Id
	}
	if (!listed) {
		t.Fatal("the other fraction must see its own players")
	}

	// Without a visible profile there's no fraction to show.
	if rows, err := repository.FindTopCasinoBalances(newUser(t).Id, 100_000); (err != nil || len(rows) != 0) {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
}

func TestTopCasinoWins(t *testing.T) {
	player := namedFundedUser(t, "Vezunchik", 0)
	other := namedFundedUser(t, "Drugoy", 0)
	start := time.Now().Add(-time.Minute)
	db := database.GetDb()

	spins := []interface{}{
		&model.CasinoSlotsSpin{UserId: player.Id, ServerSeed: "s", ServerSeedHash: "top-1-" + start.String(), ClientSeed: "c", Stops: "0,0,0", LineBet: 10, Stake: 50, Payout: 20050},
		&model.CasinoRouletteSpin{UserId: other.Id, ServerSeed: "s", ServerSeedHash: "top-2-" + start.String(), ClientSeed: "c", Bets: "[]", Stake: 10, Payout: 360},
		&model.CasinoLotteryTicket{UserId: player.Id, ServerSeed: "s", ServerSeedHash: "top-3-" + start.String(), ClientSeed: "c", Cells: "ZZZBBXXCC", Price: 1000, Payout: 3000},
		// Not wins: a loss and money back.
		&model.CasinoRouletteSpin{UserId: player.Id, ServerSeed: "s", ServerSeedHash: "top-4-" + start.String(), ClientSeed: "c", Bets: "[]", Stake: 500, Payout: 0},
		&model.CasinoLotteryTicket{UserId: other.Id, ServerSeed: "s", ServerSeedHash: "top-5-" + start.String(), ClientSeed: "c", Cells: "ZZZBBXXCC", Price: 100, Payout: 100},
		// A win, but two days old.
		&model.CasinoSlotsSpin{UserId: other.Id, ServerSeed: "s", ServerSeedHash: "top-6-" + start.String(), ClientSeed: "c", Stops: "0,0,0", LineBet: 10, Stake: 50, Payout: 100050, Created: start.Add(-48 * time.Hour)},
	}
	for _, spin := range spins {
		if err := db.Create(spin).Error; (err != nil) {
			t.Fatal(err)
		}
	}

	rows, err := repository.FindTopCasinoWins(start, 100_000)
	if (err != nil) {
		t.Fatal(err)
	}
	mine := []repository.CasinoTopWin{}
	for i, row := range rows {
		if (row.Net <= 0) {
			t.Fatalf("a non-win listed: %+v", row)
		}
		if (i > 0 && rows[i-1].Net < row.Net) {
			t.Fatal("wins must be in descending order")
		}
		if (row.UserId == player.Id || row.UserId == other.Id) {
			mine = append(mine, row)
		}
	}

	want := []struct {
		user model.User
		name string
		game string
		net int64
	}{
		{player, "Vezunchik", repository.CasinoGameSlots, 20000},
		{player, "Vezunchik", repository.CasinoGameLottery, 2000},
		{other, "Drugoy", repository.CasinoGameRoulette, 350},
	}
	if (len(mine) != len(want)) {
		t.Fatalf("listed %+v", mine)
	}
	for i, w := range want {
		if (mine[i].UserId != w.user.Id || mine[i].Username != w.name || mine[i].Game != w.game || mine[i].Net != w.net) {
			t.Errorf("win %d = %+v, want %s %s +%d", i, mine[i], w.name, w.game, w.net)
		}
	}
}

func TestLotteryBatchIsVerifiableAndSettled(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingLotterySeedHash(user.Id)

	result, err := repository.BuyLotteryTickets(user.Id, shown, "batch", 25, 6)
	if (err != nil) {
		t.Fatal(err)
	}
	if (len(result.Tickets) != 6) {
		t.Fatalf("%d tickets", len(result.Tickets))
	}

	var payouts int64
	for i, ticket := range result.Tickets {
		drawn := casino.DrawTicket(ticket.ServerSeed, casino.TicketClientSeed("batch", i))
		if (ticket.BatchIndex != i || ticket.ServerSeedHash != shown || ticket.Number != drawn.Number || ticket.Cells != string(drawn.Cells[:])) {
			t.Fatalf("ticket %d = %+v does not follow from the seeds", i, ticket)
		}
		if (ticket.Payout != drawn.Multiplier*25) {
			t.Fatalf("ticket %d payout %d", i, ticket.Payout)
		}
		payouts += ticket.Payout
	}
	assertLedgerMatches(t, user, 1000-6*25+payouts)

	// A repeat of the purchase gets the same six tickets back.
	again, err := repository.BuyLotteryTickets(user.Id, shown, "batch", 25, 6)
	if (err != nil || !again.Replayed || len(again.Tickets) != 6 || again.Tickets[3].Id != result.Tickets[3].Id) {
		t.Fatalf("replay: %+v, err = %v", again, err)
	}
	assertLedgerMatches(t, user, 1000-6*25+payouts)
}

// Every price is debited before any prize is paid: with money for five
// tickets out of six, none is bought — even if the first one would win.
func TestLotteryBatchNeedsMoneyForEveryTicket(t *testing.T) {
	user := fundedUser(t, 5*100+99)
	shown, _ := repository.PendingLotterySeedHash(user.Id)

	if _, err := repository.BuyLotteryTickets(user.Id, shown, "batch", 100, 6); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if after, _ := repository.PendingLotterySeedHash(user.Id); (after != shown) {
		t.Fatal("a refused purchase must not replace the seed")
	}
	if tickets, _ := repository.FindLotteryTickets(user.Id, 10); (len(tickets) != 0) {
		t.Fatalf("%d tickets stored after a refusal", len(tickets))
	}
	assertLedgerMatches(t, user, 599)

	if _, err := repository.BuyLotteryTickets(user.Id, shown, "batch", 100, 7); (err == nil) {
		t.Fatal("seven tickets at once must be refused")
	}
}

func usd(t *testing.T, text string) *big.Rat {
	t.Helper()
	price, err := casino.ParseUSDPrice(text)
	if (err != nil) {
		t.Fatal(err)
	}
	return price
}

func requestId(t *testing.T, name string) string {
	return fmt.Sprintf("%s-%d", name, nextVkId.Add(1))
}

func holdingOf(t *testing.T, user model.User, symbol string) int64 {
	t.Helper()
	holdings, err := repository.FindCryptoHoldings(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}
	return holdings[symbol]
}

func TestCryptoBuyAndSell(t *testing.T) {
	user := fundedUser(t, 20000)

	bought, err := repository.BuyCrypto(user.Id, requestId(t, "buy"), "BTC", 10000, usd(t, "49696.04"), "49696.04")
	if (err != nil) {
		t.Fatal(err)
	}
	if (bought.Trade.Units != 20021716 || bought.Units != 20021716 || bought.Balance != 10000) {
		t.Fatalf("bought = %+v", bought)
	}

	// The price went up 10%: selling it all now gains, minus the fee.
	sold, err := repository.SellCrypto(user.Id, requestId(t, "sell"), "BTC", 20021716, usd(t, "54665.64"), "54665.64")
	if (err != nil) {
		t.Fatal(err)
	}
	want, _ := casino.MoneyForCoins(20021716, usd(t, "54665.64"))
	if (want != 10890) {
		t.Fatalf("selling at +10%% gives %d, want 10 890", want)
	}
	if (sold.Trade.Money != want || sold.Units != 0 || sold.Balance != 10000+want) {
		t.Fatalf("sold = %+v, want %d money", sold, want)
	}
	assertLedgerMatches(t, user, 10000+want)

	trades, _ := repository.FindCryptoTrades(user.Id, 10)
	if (len(trades) != 2 || trades[0].Side != repository.CryptoSell || trades[1].Price != "49696.04") {
		t.Fatalf("trades = %+v", trades)
	}
}

func TestCryptoRefusals(t *testing.T) {
	user := fundedUser(t, 500)

	if _, err := repository.BuyCrypto(user.Id, requestId(t, "buy"), "ETH", 501, usd(t, "1611.26"), "1611.26"); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("buy over balance: err = %v", err)
	}
	if _, err := repository.SellCrypto(user.Id, requestId(t, "sell"), "ETH", 1_000_000, usd(t, "1611.26"), "1611.26"); (!errors.Is(err, repository.ErrInsufficientCoins)) {
		t.Fatalf("sell without coins: err = %v", err)
	}
	if _, err := repository.BuyCrypto(user.Id, requestId(t, "buy"), "DOGE", 100, usd(t, "0.1"), "0.1"); (err == nil) {
		t.Fatal("unknown coin accepted")
	}
	if _, err := repository.BuyCrypto(user.Id, "short", "ETH", 100, usd(t, "1611.26"), "1611.26"); (err == nil) {
		t.Fatal("bad request id accepted")
	}

	if _, err := repository.BuyCrypto(user.Id, requestId(t, "buy"), "TON", 300, usd(t, "0.6775"), "0.6775"); (err != nil) {
		t.Fatal(err)
	}
	held := holdingOf(t, user, "TON")
	if _, err := repository.SellCrypto(user.Id, requestId(t, "sell"), "TON", held+1, usd(t, "0.6775"), "0.6775"); (!errors.Is(err, repository.ErrInsufficientCoins)) {
		t.Fatalf("sell more than held: err = %v", err)
	}
	if (holdingOf(t, user, "TON") != held) {
		t.Fatal("a refused sale must not touch the holding")
	}

	// The database itself refuses a negative holding.
	if err := database.GetDb().Exec("UPDATE casino_crypto_holdings SET units = -1 WHERE user_id = ? AND symbol = 'TON'", user.Id).Error; (err == nil) {
		t.Fatal("the CHECK constraint let a holding go negative")
	}
	assertLedgerMatches(t, user, 200)
}

func TestCryptoRepeatedRequestTradesOnce(t *testing.T) {
	user := fundedUser(t, 10000)
	id := requestId(t, "double")

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repository.BuyCrypto(user.Id, id, "ETH", 1000, usd(t, "1611.26"), "1611.26"); (err != nil) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	trades, _ := repository.FindCryptoTrades(user.Id, 10)
	if (len(trades) != 1) {
		t.Fatalf("%d trades for one request", len(trades))
	}
	if (holdingOf(t, user, "ETH") != trades[0].Units) {
		t.Fatal("holding must equal the one trade")
	}
	assertLedgerMatches(t, user, 9000)
}

func TestConcurrentCryptoSalesNeverOversell(t *testing.T) {
	user := fundedUser(t, 100000)
	if _, err := repository.BuyCrypto(user.Id, requestId(t, "buy"), "BTC", 100000, usd(t, "50000"), "50000"); (err != nil) {
		t.Fatal(err)
	}
	held := holdingOf(t, user, "BTC") // 0.00198 BTC
	part := held / 5

	var wg sync.WaitGroup
	var sold atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repository.SellCrypto(user.Id, requestId(t, "sell"), "BTC", part, usd(t, "50000"), "50000")
			switch {
			case (err == nil):
				sold.Add(1)
			case errors.Is(err, repository.ErrInsufficientCoins):
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	if (sold.Load() != 5) {
		t.Fatalf("%d sales went through, want 5", sold.Load())
	}
	if (holdingOf(t, user, "BTC") != held-5*part) {
		t.Fatal("holding doesn't match the sales")
	}
	balance, _ := repository.CasinoBalance(user.Id)
	assertLedgerMatches(t, user, balance)
}

func TestTopCryptoHolders(t *testing.T) {
	whale := namedFundedUser(t, "Kit", 900_000_000)
	fish := namedFundedUser(t, "Rybka", 10_000)
	if _, err := repository.BuyCrypto(whale.Id, requestId(t, "buy"), "TON", 8_000_000, usd(t, "0.01"), "0.01"); (err != nil) {
		t.Fatal(err)
	}
	if _, err := repository.BuyCrypto(fish.Id, requestId(t, "buy"), "TON", 10_000, usd(t, "0.01"), "0.01"); (err != nil) {
		t.Fatal(err)
	}

	rows, err := repository.FindTopCryptoHolders("TON", 100_000)
	if (err != nil) {
		t.Fatal(err)
	}
	positions := map[uint]int{}
	for i, row := range rows {
		if (row.Units <= 0) {
			t.Fatalf("empty holding listed: %+v", row)
		}
		if (i > 0 && rows[i-1].Units < row.Units) {
			t.Fatal("holders must be in descending order")
		}
		positions[row.UserId] = i
		if (row.UserId == whale.Id && row.Username != "Kit") {
			t.Fatalf("name = %q", row.Username)
		}
	}
	if (positions[whale.Id] >= positions[fish.Id]) {
		t.Fatal("the bigger holder must come first")
	}
	if others, _ := repository.FindTopCryptoHolders("ETH", 100_000); (len(others) > 0) {
		for _, row := range others {
			if (row.UserId == whale.Id || row.UserId == fish.Id) {
				t.Fatal("a TON holder listed among ETH holders")
			}
		}
	}
}

func openLong(t *testing.T, user model.User, margin int64, leverage int, entry string) model.CasinoLeveragePosition {
	t.Helper()
	result, err := repository.OpenLeveragePosition(user.Id, requestId(t, "open"), "BTC", casino.LeverageLong, leverage, margin, usd(t, entry), entry)
	if (err != nil) {
		t.Fatal(err)
	}
	return result.Position
}

func TestLeverageOpenAndClose(t *testing.T) {
	user := fundedUser(t, 5000)
	position := openLong(t, user, 1000, 10, "50000")
	if (position.Notional != 10000 || position.OpenFee != 10 || position.Status != model.LeverageStatusOpen) {
		t.Fatalf("position = %+v", position)
	}
	assertLedgerMatches(t, user, 5000-1010)

	// +3% at ×10: payout = 1000 + 300 − funding − 10 closing fee.
	closedAt := position.Opened.Add(time.Hour)
	result, err := repository.CloseLeveragePosition(user.Id, position.Id, usd(t, "51500"), "51500", closedAt)
	if (err != nil) {
		t.Fatal(err)
	}
	if (result.Position.Status != model.LeverageStatusClosed || result.Position.Payout != 1289 || result.Position.Funding != 1 || result.Position.CloseFee != 10) {
		t.Fatalf("closed = %+v", result.Position)
	}
	assertLedgerMatches(t, user, 5000-1010+1289)

	if _, err := repository.CloseLeveragePosition(user.Id, position.Id, usd(t, "60000"), "60000", closedAt); (!errors.Is(err, repository.ErrPositionNotOpen)) {
		t.Fatalf("closing twice: err = %v", err)
	}
	assertLedgerMatches(t, user, 5000-1010+1289)
}

func TestLeverageRefusals(t *testing.T) {
	user := fundedUser(t, 1000)
	// Margin 1000 + fee 10 > balance 1000.
	if _, err := repository.OpenLeveragePosition(user.Id, requestId(t, "open"), "BTC", casino.LeverageLong, 10, 1000, usd(t, "50000"), "50000"); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if _, err := repository.OpenLeveragePosition(user.Id, requestId(t, "open"), "BTC", casino.LeverageLong, 3, 100, usd(t, "50000"), "50000"); (err == nil) {
		t.Fatal("×3 accepted")
	}
	other := fundedUser(t, 1000)
	position := openLong(t, other, 100, 2, "50000")
	if _, err := repository.CloseLeveragePosition(user.Id, position.Id, usd(t, "50000"), "50000", time.Now()); (!errors.Is(err, repository.ErrPositionNotOpen)) {
		t.Fatalf("closing someone else's position: err = %v", err)
	}
	assertLedgerMatches(t, user, 1000)
}

func TestLeverageRepeatedOpenIsOnce(t *testing.T) {
	user := fundedUser(t, 5000)
	id := requestId(t, "double-open")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repository.OpenLeveragePosition(user.Id, id, "ETH", casino.LeverageShort, 5, 200, usd(t, "1611.26"), "1611.26"); (err != nil) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	open, _ := repository.FindOpenLeveragePositions(user.Id)
	if (len(open) != 1) {
		t.Fatalf("%d positions for one request", len(open))
	}
	assertLedgerMatches(t, user, 5000-200-1)
}

// The liquidation check closes only what's under water — and a manual close
// racing a liquidation settles the position exactly once.
func TestLeverageLiquidation(t *testing.T) {
	user := fundedUser(t, 10000)
	risky := openLong(t, user, 1000, 10, "50000")
	safe := openLong(t, user, 1000, 2, "50000")
	now := time.Now()

	// Down 5%: ×10 is still above its line (45 050), nothing happens.
	price := func(symbol string) (coinbase.Price, error) {
		return coinbase.Price{Symbol: symbol, USD: usd(t, "47500"), Text: "47500"}, nil
	}
	scheduler.CheckLiquidations(now, price)
	open, _ := repository.FindOpenLeveragePositions(user.Id)
	if (len(open) != 2) {
		t.Fatalf("%d open after −5%%, want 2", len(open))
	}

	// Down 20% at once, far past the line: ×10 goes, its margin and nothing
	// more is lost; ×2 survives.
	crash := func(symbol string) (coinbase.Price, error) {
		return coinbase.Price{Symbol: symbol, USD: usd(t, "40000"), Text: "40000"}, nil
	}
	scheduler.CheckLiquidations(now, crash)
	open, _ = repository.FindOpenLeveragePositions(user.Id)
	if (len(open) != 1 || open[0].Id != safe.Id) {
		t.Fatalf("open after the crash: %+v", open)
	}
	closed, _ := repository.FindClosedLeveragePositions(user.Id, 10)
	if (len(closed) != 1 || closed[0].Id != risky.Id || closed[0].Status != model.LeverageStatusLiquidated || closed[0].Payout != 0) {
		t.Fatalf("closed = %+v", closed)
	}
	assertLedgerMatches(t, user, 10000-2*1000-10-2)

	// A failing price source liquidates nothing.
	if scheduler.CheckLiquidations(now, func(string) (coinbase.Price, error) { return coinbase.Price{}, coinbase.ErrUnavailable }) != 0 {
		t.Fatal("no price, no liquidation")
	}

	// Close and liquidate the ×2 at once, at a price under its line.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		repository.CloseLeveragePosition(user.Id, safe.Id, usd(t, "20000"), "20000", now)
	}()
	go func() {
		defer wg.Done()
		repository.LiquidateLeveragePosition(user.Id, safe.Id, usd(t, "20000"), "20000", now)
	}()
	wg.Wait()

	closed, _ = repository.FindClosedLeveragePositions(user.Id, 10)
	if (len(closed) != 2 || closed[0].Status != model.LeverageStatusLiquidated) {
		t.Fatalf("closed = %+v", closed)
	}
	var credits int64
	database.GetDb().Model(&model.CasinoLedgerEntry{}).Where("ref_id = ? AND kind LIKE 'leverage_close:%'", safe.Id).Count(&credits)
	if (credits != 0) {
		t.Fatal("a liquidated position pays nothing")
	}
	assertLedgerMatches(t, user, 10000-2*1000-10-2)
}

func TestTopLeverageWins(t *testing.T) {
	user := namedFundedUser(t, "Spekulyant", 100_000)
	winner := openLong(t, user, 50_000, 10, "50000")
	loser := openLong(t, user, 1_000, 10, "50000")
	if _, err := repository.CloseLeveragePosition(user.Id, winner.Id, usd(t, "60000"), "60000", time.Now()); (err != nil) {
		t.Fatal(err)
	}
	if _, err := repository.CloseLeveragePosition(user.Id, loser.Id, usd(t, "49000"), "49000", time.Now()); (err != nil) {
		t.Fatal(err)
	}

	rows, err := repository.FindTopLeverageWins(time.Now().Add(-time.Hour), 100_000)
	if (err != nil) {
		t.Fatal(err)
	}
	mine := []repository.CasinoTopLeverage{}
	for _, row := range rows {
		if (row.Net <= 0) {
			t.Fatalf("a loss listed: %+v", row)
		}
		if (row.UserId == user.Id) {
			mine = append(mine, row)
		}
	}
	// +20% at ×10 on 50 000: 100 000 profit − fees and funding.
	if (len(mine) != 1 || mine[0].Username != "Spekulyant" || mine[0].Leverage != 10 || mine[0].Net < 99_000) {
		t.Fatalf("mine = %+v", mine)
	}
}

// One line played: the stake is the line bet, and only the middle row pays.
func TestSlotsSpinOnOneLine(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingSlotsSeedHash(user.Id)

	result, err := repository.SpinSlots(user.Id, shown, "one line", 10, 1)
	if (err != nil) {
		t.Fatal(err)
	}
	spin := result.Spin
	stops := casino.SlotsStops(spin.ServerSeed, "one line")
	if (spin.Lines != 1 || spin.Stake != 10 || spin.Payout != casino.SlotsPayout(casino.SlotsWindow(stops), 10, 1)) {
		t.Fatalf("spin = %+v", spin)
	}
	assertLedgerMatches(t, user, 1000-10+spin.Payout)

	if _, err := repository.SpinSlots(user.Id, result.NextSeedHash, "seed", 10, 6); (err == nil) {
		t.Fatal("six lines accepted")
	}
}

func TestActivityCreditsOnceAndDoubles(t *testing.T) {
	user := newUser(t)
	sent := now.Add(-10 * time.Minute)
	text := "Вышел на балкон. Это тоже считается.\nТы получил:\nДеньги: 30💵"
	reward, ok := casino.ParseActivity(text)
	if (!ok) {
		t.Fatal("not recognized")
	}

	credit, err := repository.CreditCasinoActivity(user.Id, sent, text, reward, map[casino.Activity]bool{casino.ActivityWalk: true})
	if (err != nil || credit.Amount != 60 || len(credit.Doubled) != 1 || credit.Duplicate) {
		t.Fatalf("credit = %+v, err = %v", credit, err)
	}

	// The same message again — concurrently, too — pays nothing more.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			again, err := repository.CreditCasinoActivity(user.Id, sent, text, reward, map[casino.Activity]bool{casino.ActivityWalk: true})
			if (err != nil || again.Amount != 0 || !again.Duplicate) {
				t.Errorf("repeat: credit = %+v, err = %v", again, err)
			}
		}()
	}
	wg.Wait()

	// Another walk, when work is the doubled one, pays single.
	other := "Вышел погулять. Забыл маску, пришлось вернуться.\nТы получил:\nДеньги: 25💵"
	otherReward, _ := casino.ParseActivity(other)
	credit, err = repository.CreditCasinoActivity(user.Id, sent, other, otherReward, map[casino.Activity]bool{casino.ActivityWork: true})
	if (err != nil || credit.Amount != 25 || len(credit.Doubled) != 0) {
		t.Fatalf("credit = %+v, err = %v", credit, err)
	}

	assertLedgerMatches(t, user, 85)

	var kinds []string
	database.GetDb().Model(&model.CasinoLedgerEntry{}).Where("user_id = ?", user.Id).Order("id").Pluck("kind", &kinds)
	if (len(kinds) != 2 || kinds[0] != "activity:walk:x2" || kinds[1] != "activity:walk") {
		t.Fatalf("kinds = %v", kinds)
	}
}

func TestFractionCasinoActivityIsStored(t *testing.T) {
	var fraction model.Fraction
	database.GetDb().First(&fraction)
	if err := repository.SetFractionCasinoActivity(&fraction, "work"); (err != nil) {
		t.Fatal(err)
	}
	defer repository.SetFractionCasinoActivity(&fraction, "")

	stored, err := repository.FindOneFractionById(fraction.Id)
	if (err != nil || stored.CasinoDoubledActivity != "work") {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
}

func TestBingoGameIsVerifiableAndSettled(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, err := repository.PendingBingoSeedHash(user.Id)
	if (err != nil) {
		t.Fatal(err)
	}
	lotteryHash, _ := repository.PendingLotterySeedHash(user.Id)
	if (lotteryHash == shown) {
		t.Fatal("bingo must have its own seed")
	}

	result, err := repository.PlayBingo(user.Id, shown, "my seed", 25, 3)
	if (err != nil) {
		t.Fatal(err)
	}
	game := result.Game
	round := casino.PlayBingo(game.ServerSeed, "my seed", 3)
	var payout int64
	lines := []string{}
	for i, cardLines := range round.Lines {
		payout += round.Multipliers[i] * 25
		lines = append(lines, strconv.Itoa(len(cardLines)))
	}
	if (casino.ServerSeedHash(game.ServerSeed) != shown || game.Lines != strings.Join(lines, ",") || game.Stake != 75 || game.Payout != payout) {
		t.Fatalf("game = %+v, want payout %d and lines %v", game, payout, lines)
	}
	if (!strings.HasPrefix(game.Balls, strconv.Itoa(round.Balls[0])+",") || strings.Count(game.Balls, ",") != casino.BingoDraws-1) {
		t.Fatalf("balls = %q", game.Balls)
	}
	if (result.NextSeedHash == shown) {
		t.Fatal("a game must replace the pending seed")
	}
	if after, _ := repository.PendingLotterySeedHash(user.Id); (after != lotteryHash) {
		t.Fatal("bingo must not touch the lottery seed")
	}
	assertLedgerMatches(t, user, 1000-75+payout)

	// The same hash again replays the game, charging nothing.
	again, err := repository.PlayBingo(user.Id, shown, "my seed", 25, 3)
	if (err != nil || !again.Replayed || again.Game.Id != game.Id) {
		t.Fatalf("replay: %+v, %v", again, err)
	}
	assertLedgerMatches(t, user, 1000-75+payout)
}

func TestBingoRefusalKeepsTheSeed(t *testing.T) {
	user := fundedUser(t, 99)
	shown, _ := repository.PendingBingoSeedHash(user.Id)
	// 4 × 25 = 100: more than the balance, though one card would fit.
	if _, err := repository.PlayBingo(user.Id, shown, "seed", 25, 4); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	if after, _ := repository.PendingBingoSeedHash(user.Id); (after != shown) {
		t.Fatal("a refused game must not replace the seed")
	}
	if _, err := repository.PlayBingo(user.Id, strings.Repeat("0", 64), "seed", 1, 1); (!errors.Is(err, repository.ErrSeedChanged)) {
		t.Fatalf("stale hash: err = %v", err)
	}
	if _, err := repository.PlayBingo(user.Id, shown, "seed", 1, casino.BingoMaxCards+1); (err == nil) {
		t.Fatal("more cards than allowed accepted")
	}
	games, _ := repository.FindBingoGames(user.Id, 10)
	if (len(games) != 0) {
		t.Fatalf("%d games stored", len(games))
	}
	assertLedgerMatches(t, user, 99)
}

func TestConcurrentRepeatedBingoIsPlayedOnce(t *testing.T) {
	user := fundedUser(t, 1000)
	shown, _ := repository.PendingBingoSeedHash(user.Id)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repository.PlayBingo(user.Id, shown, "seed", 50, 2); (err != nil) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	games, _ := repository.FindBingoGames(user.Id, 10)
	if (len(games) != 1) {
		t.Fatalf("%d stored games, want 1", len(games))
	}
	assertLedgerMatches(t, user, 1000-100+games[0].Payout)
}
