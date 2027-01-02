package messageHandler

import (
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/inventory"
	"jiqiren/bot/messageHandler/plain"
)

// An anonymized level-9 profile (see CLAUDE.md): no 💿/📄/💽/📑 resource
// lines yet, ⚡ status, a fraction ad above it.
const lowLevelProfile = `Huǒqiáng> Нет отряда? Подайте заявку в AH! Там помогут стать сильнее! Офис — отряд — подать заявку — AH

Не забывайте сливать деньги перед битвой!

⚡Testoviy Igrok (AH | 🈵Huǒqiáng)

💻: 9; 💡: 1984/2080
💵: 17; 📈: 9
🔘: 0; 💸: 4810233.517
🔥: 5/5; 🔋: 187%

📡: 12; 💾: 7
📱: 11; 🔎: 4

До 🛌: 39 ч. 12 мин.`

func TestIsProfileMessage(t *testing.T) {
	if (!isProfileMessage(lowLevelProfile)) {
		t.Fatal("a low-level profile without resource lines must count as a profile")
	}

	summary := "Инвентарь:\n\n🎒Рюкзак:\n👨🏻‍💻💻Домашний сервак (+68📡, +43💾, +30📱, +4🔎)\n\n🏡Дом: 2 предмета"
	if (isProfileMessage(summary)) {
		t.Fatal("an inventory screen must not count as a profile")
	}

	if _, isInventory := inventory.DetectKind(lowLevelProfile); (isInventory) {
		t.Fatal("a profile must not be detected as an inventory screen")
	}
}

func TestMessageKindDetectors(t *testing.T) {
	report := battleReportStart + "12.11 …\n" + battleReportEnd
	if (!isBattleReport(report) || isBattleReport(battleReportStart+"…") || isBattleReport("…"+battleReportEnd)) {
		t.Fatal("a battle report is framed by both its start and its end")
	}

	if (!isTeamProjectResult(teamProjectResultPrefix1+" …") || !isTeamProjectResult(teamProjectResultPrefix2+" …") || isTeamProjectResult("…")) {
		t.Fatal("team project result prefixes")
	}

	for _, cmd := range []string{cmdInventoryStart, cmdInventoryFinish, cmdInventoryContinue, cmdInventoryApply, cmdInventoryCancel} {
		if (!isInventoryCommand(cmd)) {
			t.Errorf("%s is an inventory command", cmd)
		}
	}

	if (isInventoryCommand("profile") || isInventoryCommand("")) {
		t.Fatal("not inventory commands")
	}
}

func TestSleepReminderNote(t *testing.T) {
	sleepAt := time.Date(2027, 1, 1, 9, 30, 0, 0, time.UTC) // 12:30 MSK
	want := "😴Уснёт 01.01 в 12:30 и проспит битву — отправьте персонажа спать."
	if got := sleepReminderNote(sleepAt); (got != want) {
		t.Fatalf("got %q", got)
	}
}

func TestActivityNote(t *testing.T) {
	credited := &plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "walk", Credit: repository.CasinoActivityCredit{Amount: 60, Doubled: []casino.Activity{casino.ActivityWalk}}}
	cases := []struct {
		result *plain.ActivityResponse
		want string
	}{
		{&plain.ActivityResponse{}, "🎰 Не засчитано — сначала отправьте боту профиль."},
		{&plain.ActivityResponse{IsUserExist: true, IsStale: true}, "🎰 Не засчитано — сообщение старше 6 часов."},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Credit: repository.CasinoActivityCredit{Amount: 30}}, "🎰 +30💵 в казино"},
		{credited, "🎰 +60💵 в казино — ×2 за прогулку"},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "walk", Credit: repository.CasinoActivityCredit{Amount: 30}}, "🎰 +30💵 в казино\nСейчас действует удвоение для прогулки"},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "work", Credit: repository.CasinoActivityCredit{Amount: 30}}, "🎰 +30💵 в казино\nСейчас действует удвоение для работы"},
		// By path: a blackhat (⬛) doubled for a walk, a whitehat (⬜) told theirs is work.
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "way", Way: 1, Credit: repository.CasinoActivityCredit{Amount: 60, Doubled: []casino.Activity{casino.ActivityWalk}}}, "🎰 +60💵 в казино — ×2 за прогулку"},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "way", Way: 2, Credit: repository.CasinoActivityCredit{Amount: 30}}, "🎰 +30💵 в казино\nСейчас удвоение по пути: вашему — за работу"},
		// Left to chance: by path without a path, or random.
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "way", Credit: repository.CasinoActivityCredit{Amount: 60, Doubled: []casino.Activity{casino.ActivityWork}}}, "🎰 +60💵 в казино — 🍀 повезло, депозит удвоен"},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Rule: "random", Way: 3, Credit: repository.CasinoActivityCredit{Amount: 30}}, "🎰 +30💵 в казино\nСейчас удвоение с шансом 50% — в этот раз не повезло"},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true, Credit: repository.CasinoActivityCredit{Duplicate: true}}, "🎰 Уже засчитано."},
		{&plain.ActivityResponse{IsUserExist: true, IsStored: true}, ""},
	}
	for _, c := range cases {
		if got := activityNote(c.result); (got != c.want) {
			t.Errorf("activityNote(%+v) = %q, want %q", c.result, got, c.want)
		}
	}
}

func TestActivityIsKnownGameMessage(t *testing.T) {
	if (!isKnownGameMessage("Вышел на балкон. Это тоже считается.\n\nТы получил:\nДеньги: 30💵")) {
		t.Fatal("a walk should be a known game message")
	}
	if (isKnownGameMessage("Ты сходил в качалку.\n\nТы получил:\nДеньги: 30💵")) {
		t.Fatal("an unlisted activity should not be")
	}
}
