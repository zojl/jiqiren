package casino

import (
	"testing"
	"time"
)

// Game messages below are real ones with the numbers changed.

const workShort = `Ты посетил важный созвон, пока ходил на обед.

Ты получил:
Заказы: 🖨🎛👔🔓🔏
Деньги: 27💵
Опыт: 31💡
VKCoins: 120433.512💸
Страницы: 26📄
Радиодетали: 11💿
Инструкции: 2📑
Микрочипы: 2💽
Дошики: 1🍜`

const workWithOrders = `За время работы ты оформил 3 отчета и 2 презентации, прошел Скайрим и выпил кофе.

Ты получил:
Деньги: 11💵
Опыт: 9💡
VKCoins: 70211.104💸

Тебе достался заказ по теме 🖨Эникейства.
Ты получил:
Деньги: 2💵
Опыт: 3💡

Тебе достался заказ по теме 🎛Сисадминства.
Ты получил:
Деньги: 3💵
Опыт: 4💡
Страницы: 2📄

Тебе достался заказ по теме 🔏SOC/SIEM.
Ты получил:
Деньги: 6💵
Опыт: 6💡
Радиодетали: 5💿`

const walkExtendedTwice = `Прогулялся по страничкам сайта HackerWars.

Ты решил погулять ещё 3 минуты и 30 секунд...

Ты получил:
Заказы: ⌨🔧💥🏧👁
Деньги: 33💵
Опыт: 29💡
Страницы: 12📄
Микрочипы: 1💽
Прогулялся по виртуальной копии Эрмитажа.

Ты получил:
Заказы: ⌨🔧💥🏧👁
Деньги: 28💵
Опыт: 27💡
#⃣Сканер Lite`

func TestParseActivity(t *testing.T) {
	cases := []struct {
		name string
		text string
		want ActivityReward
	}{
		{"short work", workShort, ActivityReward{ActivityWork: 27}},
		{"work with orders", workWithOrders, ActivityReward{ActivityWork: 11 + 2 + 3 + 6}},
		{"two walks in one message", walkExtendedTwice, ActivityReward{ActivityWalk: 33 + 28}},
		{"walk without money", "Вышел на балкон. Это тоже считается.\n\nТы получил:\nОпыт: 30💡", ActivityReward{}},
		// Small differences in the text don't matter.
		{"other numbers, е for ё, no trailing space", "  за время работы ты оформил 4 отчета и 1 презентации, прошел Скайрим и выпил кофе.  \nТы получил:\nДеньги: 5💵", ActivityReward{ActivityWork: 5}},
		{"extended work", "Играл в комп, смотрел стримы... Короче, удалёнка.\n\nТы решил поработать ещё 3 минуты и 30 секунд...\n\nТы получил:\nДеньги: 9💵\nVKCoins: 110026.418💸\n\nТебе достался заказ по теме 🔏SOC/SIEM.\nТы получил:\nДеньги: 5💵", ActivityReward{ActivityWork: 14}},
		{"walk with orders", "По улице не прогуляешься. Пришлось гулять по Doodle-картам своего города.\n\nТы получил:\nДеньги: 5💵\nОпыт: 12💡\n\nТебе достался заказ по теме ⌨Прогерства.\nТы получил:\nДеньги: 4💵\n\nТебе достался заказ по теме 🏧Кардинга.\nТы получил:\nДеньги: 6💵\nРадиодетали: 7💿", ActivityReward{ActivityWalk: 15}},
		{"not enough motivation", "Работать было не очень интересно, зато заплатили неплохо.\n\nТы хотел ещё поработать, но тебе не хватило мотивации!\n\nТы получил:\nЗаказы: 🖨🎛👔🔓🔏\nДеньги: 31💵\nVKCoins: 61624.033💸", ActivityReward{ActivityWork: 31}},
		{"not enough motivation for a walk", "Вышел на балкон. Это тоже считается.\nТы хотел ещё погулять, но тебе не хватило мотивации!\nТы получил:\nДеньги: 20💵", ActivityReward{ActivityWalk: 20}},
		{"parentheses", "Отлично сходил на (видео)конференцию.\n\nТы получил:\nДеньги: 12💵\n\nТебе достался заказ по теме 🖨Эникейства.\nТы получил:\nДеньги: 2💵", ActivityReward{ActivityWork: 14}},
		{"ellipsis character", "Смотрел несколько минут в окно… Ну а что еще делать?\nТы получил:\nДеньги: 7💵", ActivityReward{ActivityWalk: 7}},
	}

	for _, c := range cases {
		reward, ok := ParseActivity(c.text)
		if (!ok) {
			t.Errorf("%s: not recognized", c.name)
			continue
		}
		if (len(reward) != len(c.want)) {
			t.Errorf("%s: reward = %v, want %v", c.name, reward, c.want)
			continue
		}
		for activity, money := range c.want {
			if (reward[activity] != money) {
				t.Errorf("%s: reward = %v, want %v", c.name, reward, c.want)
			}
		}
	}
}

func TestParseActivityRefuses(t *testing.T) {
	cases := map[string]string{
		"unknown activity": "Ты сходил в качалку.\n\nТы получил:\nДеньги: 40💵",
		"no reward block": "Вышел на балкон. Это тоже считается.",
		"reward before any activity": "Ты получил:\nДеньги: 40💵\nВышел на балкон. Это тоже считается.",
		// An unknown activity after a known one: its money must not be
		// counted as the known one's.
		"unknown activity after a known one": "Вышел на балкон. Это тоже считается.\nТы получил:\nДеньги: 10💵\nТы сходил в качалку.\nТы получил:\nДеньги: 40💵",
		"battle report": "Результаты битвы за 01.01.2027\nТы получил:\nДеньги: 40💵\nОпыт: 5💡",
		"team project": "Ты вложился в запил командного проекта.\nТы получил:\nДеньги: 40💵",
	}

	for name, text := range cases {
		if reward, ok := ParseActivity(text); (ok) {
			t.Errorf("%s: recognized as %v", name, reward)
		}
	}
}

func TestLooksLikeActivity(t *testing.T) {
	if (!LooksLikeActivity("Ты сходил в качалку.\n\nТы получил:\nДеньги: 40💵\nОпыт: 3💡")) {
		t.Fatal("an unknown activity with money should look like one")
	}
	if (LooksLikeActivity("Вышел на балкон. Это тоже считается.\nТы получил:\nОпыт: 30💡") || LooksLikeActivity("привет")) {
		t.Fatal("a message with no money reward isn't one")
	}
}

func TestActivityPhrasesAreDistinct(t *testing.T) {
	count := 0
	for _, phrases := range activityPhrases {
		count += len(phrases)
	}
	if (len(activityByPhrase) != count) {
		t.Fatalf("%d phrases, %d after normalizing — two of them collide", count, len(activityByPhrase))
	}
	for phrase := range activityByPhrase {
		if (phrase == activityRewardHeader) {
			t.Fatal("a phrase collides with the reward header")
		}
	}
}

func TestActivityIsFresh(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if (!ActivityIsFresh(now.Add(-6*time.Hour), now) || !ActivityIsFresh(now.Add(-5*time.Hour), now) || !ActivityIsFresh(now.Add(time.Minute), now)) {
		t.Fatal("a message within six hours should be fresh")
	}
	if (ActivityIsFresh(now.Add(-6*time.Hour-time.Minute), now) || ActivityIsFresh(now.Add(10*time.Minute), now)) {
		t.Fatal("an old or far-future message should not be fresh")
	}
}

func TestWayActivity(t *testing.T) {
	// ⬛ and 🔲 (black first) walk; ⬜ and 🔳 (white first) work.
	cases := map[uint]Activity{1: ActivityWalk, 3: ActivityWalk, 2: ActivityWork, 4: ActivityWork}
	for way, want := range cases {
		if got, ok := WayActivity(way); (!ok || got != want) {
			t.Errorf("WayActivity(%d) = %q, %v; want %q", way, got, ok, want)
		}
	}
	if _, ok := WayActivity(0); (ok) {
		t.Fatal("no path has no activity")
	}
}

func TestActivityDoubled(t *testing.T) {
	heads := func() bool { return true }
	tails := func() bool { return false }
	noToss := func() bool { t.Fatal("tossed a coin the rule doesn't need"); return false }

	cases := []struct {
		name string
		activity Activity
		rule string
		way uint
		coin func() bool
		want bool
	}{
		{"none", ActivityWalk, "", 1, noToss, false},
		{"picked activity", ActivityWalk, "walk", 0, noToss, true},
		{"other activity", ActivityWork, "walk", 0, noToss, false},
		{"blackhat walks", ActivityWalk, DoubleByWay, 1, noToss, true},
		{"blackhat works", ActivityWork, DoubleByWay, 3, noToss, false},
		{"whitehat works", ActivityWork, DoubleByWay, 4, noToss, true},
		{"no path, lucky", ActivityWork, DoubleByWay, 0, heads, true},
		{"no path, unlucky", ActivityWalk, DoubleByWay, 0, tails, false},
		{"random, lucky", ActivityWork, DoubleRandom, 2, heads, true},
		{"random, unlucky", ActivityWalk, DoubleRandom, 1, tails, false},
	}
	for _, c := range cases {
		if got := ActivityDoubled(c.activity, c.rule, c.way, c.coin); (got != c.want) {
			t.Errorf("%s: doubled = %v, want %v", c.name, got, c.want)
		}
	}

	if (!DoubledByChance(DoubleRandom, 1) || !DoubledByChance(DoubleByWay, 0) || DoubledByChance(DoubleByWay, 2) || DoubledByChance("walk", 0)) {
		t.Fatal("DoubledByChance")
	}
	for _, rule := range []string{"", "work", "walk", "way", "random"} {
		if (!ValidDoublingRule(rule)) {
			t.Errorf("%q refused", rule)
		}
	}
	if (ValidDoublingRule("swim")) {
		t.Fatal("unknown rule accepted")
	}
}

func TestActivityKey(t *testing.T) {
	sent := time.Unix(1798000000, 0)
	a := ActivityKey(1, sent, workShort, ActivityWork)
	if (a != ActivityKey(1, sent, workShort, ActivityWork)) {
		t.Fatal("the same message must have the same key")
	}
	if (a == ActivityKey(1, sent, workWithOrders, ActivityWork) || a == ActivityKey(2, sent, workShort, ActivityWork) || a == ActivityKey(1, sent.Add(time.Second), workShort, ActivityWork)) {
		t.Fatal("different messages must have different keys")
	}
	if (len(a) > 128) {
		t.Fatal("key longer than the column")
	}
}
