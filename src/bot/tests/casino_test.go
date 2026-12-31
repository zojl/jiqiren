// Database tests: they need a real (throwaway!) Postgres and are skipped
// without one. The schema is migrated on start, and each test works with
// its own freshly created users.
//
//	TEST_DATABASE_DSN="host=localhost user=postgres dbname=jiqiren_test sslmode=disable" go test ./tests/
package tests

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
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
