package casino

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Activities: a forwarded "ты поработал" / "ты погулял" message credits the
// money it reports. The game has more activities than these two, and
// work and walks look alike (both may or may not come with orders), so a
// message is told apart only by its opening phrase, from a closed list.
// Anything not on the list pays nothing — a new phrase just goes
// uncounted until it's added, it's never mistaken for another activity.

type Activity string

const (
	ActivityWork Activity = "work"
	ActivityWalk Activity = "walk"
)

func ValidActivity(activity string) bool {
	return activity == string(ActivityWork) || activity == string(ActivityWalk)
}

// Doubling rules a fraction can pick (model.Fraction.CasinoDoubledActivity):
// "" none, an Activity ("work" / "walk") — that one pays double, or:
const (
	// DoubleByWay: each player's path decides — see WayActivity; a player
	// without one gets a coin toss.
	DoubleByWay = "way"
	// DoubleRandom: any activity pays double on a coin toss (50%).
	DoubleRandom = "random"
)

func ValidDoublingRule(rule string) bool {
	return rule == "" || ValidActivity(rule) || rule == DoubleByWay || rule == DoubleRandom
}

// WayActivity is the activity a path pays double for under DoubleByWay:
// the first path decides — blackhats (⬛, and 🔲: black first, white
// second) walk, whitehats (⬜, and 🔳: white first) work. ok is false
// for no path. Ways are as model.Profile.Way stores them.
func WayActivity(way uint) (Activity, bool) {
	switch (way) {
	case 1, 3:
		return ActivityWalk, true
	case 2, 4:
		return ActivityWork, true
	}

	return "", false
}

// ActivityDoubled decides whether activity pays double under rule for a
// player on way; coin is a fair coin (true: double), tossed only when the
// rule leaves it to chance (see DoubledByChance).
func ActivityDoubled(activity Activity, rule string, way uint, coin func() bool) bool {
	switch (rule) {
	case DoubleByWay:
		if wayActivity, ok := WayActivity(way); (ok) {
			return activity == wayActivity
		}
		return coin()
	case DoubleRandom:
		return coin()
	}

	return rule != "" && string(activity) == rule
}

// DoubledByChance: under rule, a player on way gets doubled by a coin
// toss (50%) rather than by the activity.
func DoubledByChance(rule string, way uint) bool {
	if (rule == DoubleRandom) {
		return true
	}
	_, hasWay := WayActivity(way)

	return rule == DoubleByWay && !hasWay
}

// ActivityMaxAge: only messages this fresh are credited, so nobody can
// forward a backlog of old ones.
const ActivityMaxAge = 60 * time.Minute

// activityClockSkew tolerates a message dated slightly ahead of the bot's
// clock.
const activityClockSkew = 2 * time.Minute

var activityPhrases = map[Activity][]string{
	ActivityWork: {
		"Пообщался с коллегами, узнал много нового...",
		"За время работы ты оформил 3 отчета и 2 презентации, прошел Скайрим и выпил кофе.",
		"Рабочий день закончился. По крайней мере по твоему мнению.",
		"Ты сходил в офис, чтобы насладиться бесплатным кофе.",
		"Поработал из дома. Было немного непривычно.",
		"Делу время, потехе час. Даже несколько минут - это время.",
		"Играл в комп, смотрел стримы... Короче, удалёнка.",
		"Ты закончил играть в косынку.",
		"Работать было не очень интересно, зато заплатили неплохо.",
		"Ты посетил важный созвон, пока ходил на обед.",
		"Отлично сходил на (видео)конференцию.",
	},
	ActivityWalk: {
		"Ты прослушал несколько интересных советов от бездомного.",
		"Вышел на балкон. Это тоже считается.",
		"Вышел погулять. Забыл маску, пришлось вернуться.",
		"Отправился в путешествие до ближайшего магазина.",
		"На прогулке заметил подозрительного человека. Оказалось, что это твое отражение.",
		"Смотрел несколько минут в окно... Ну а что ещё делать?",
		"Отвлёкся от телефона. Заметил, что в твоем районе построили несколько новых домов.",
		"Прогулялся по страничкам сайта HackerWars.",
		"Прогулялся по виртуальной копии Эрмитажа.",
		"Мог бы ещё погулять, но у погоды были свои планы.",
		"По улице не прогуляешься. Пришлось гулять по Doodle-картам своего города.",
	},
}

var activityByPhrase = func() map[string]Activity {
	byPhrase := map[string]Activity{}
	for activity, phrases := range activityPhrases {
		for _, phrase := range phrases {
			byPhrase[normalizeActivityLine(phrase)] = activity
		}
	}

	return byPhrase
}()

var activitySpaces = regexp.MustCompile(`\s+`)
var activityDigits = regexp.MustCompile(`\d+`)

// normalizeActivityLine makes small differences in the game's text not
// matter: case, spacing, ё/е, the kind of dash or ellipsis, and numbers
// ("3 отчета" may well be "4 отчета" next time).
func normalizeActivityLine(line string) string {
	line = strings.ToLower(strings.TrimSpace(line))
	line = strings.NewReplacer("ё", "е", "…", "...", "—", "-", "–", "-", "−", "-").Replace(line)
	line = activityDigits.ReplaceAllString(line, "#")

	return activitySpaces.ReplaceAllString(line, " ")
}

const activityRewardHeader = "ты получил:"

// Lines that may stand between an activity and its reward: a walk or
// work extended by a few minutes (or one that wasn't, for lack of
// motivation), or an order that came with it.
var activityLeadIns = []*regexp.Regexp{
	regexp.MustCompile(`^ты решил (?:погулять|поработать) еще .+\.\.\.$`),
	regexp.MustCompile(`^ты хотел еще (?:погулять|поработать), но тебе не хватило мотивации!$`),
	regexp.MustCompile(`^тебе достался заказ по теме .+\.$`),
}

var activityMoneyLine = regexp.MustCompile(`^деньги: ?(\d{1,9})💵$`)

// moneyLine prepares a line for activityMoneyLine — without
// normalizeActivityLine's masking of numbers, which are the point here.
func moneyLine(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ActivityReward is what a recognized message pays, per activity — one
// message normally holds one activity, but an extended walk carries two.
type ActivityReward map[Activity]int64

// ParseActivity reads a forwarded game message. ok is false unless every
// reward block in it belongs to a known activity: a block whose activity
// isn't recognized makes the whole message unrecognized, so its money is
// never counted toward the wrong activity.
//
// The message is a run of activities, each its phrase line, optional
// lead-ins (see activityLeadIns) and one or more "Ты получил:" blocks; the
// money of every block counts.
func ParseActivity(text string) (reward ActivityReward, ok bool) {
	reward = ActivityReward{}
	var current Activity
	previous := ""
	inReward := false
	blocks := 0

	for _, raw := range strings.Split(text, "\n") {
		line := normalizeActivityLine(raw)
		if (line == "") {
			continue
		}

		if activity, known := activityByPhrase[line]; (known) {
			current = activity
			inReward = false
			previous = line
			continue
		}

		if (line == activityRewardHeader) {
			if (current == "" || !activityRewardMayFollow(previous)) {
				return nil, false
			}
			inReward = true
			blocks++
			previous = line
			continue
		}

		if (inReward) {
			if match := activityMoneyLine.FindStringSubmatch(moneyLine(raw)); (match != nil) {
				money, _ := strconv.ParseInt(match[1], 10, 64)
				reward[current] += money
			}
		}
		previous = line
	}

	if (blocks == 0) {
		return nil, false
	}

	return reward, true
}

// activityRewardMayFollow: a reward block must come right after its
// activity's phrase or one of its lead-ins. After anything else — an
// activity not on the list, say — whose reward it is isn't known.
func activityRewardMayFollow(previous string) bool {
	if _, known := activityByPhrase[previous]; (known) {
		return true
	}

	for _, leadIn := range activityLeadIns {
		if (leadIn.MatchString(previous)) {
			return true
		}
	}

	return false
}

// LooksLikeActivity: a message with a money reward that ParseActivity
// didn't take — likely an activity phrase missing from the list, worth
// logging so it can be added.
func LooksLikeActivity(text string) bool {
	lines := strings.Split(text, "\n")
	for i := 0; i+1 < len(lines); i++ {
		if (normalizeActivityLine(lines[i]) == activityRewardHeader && activityMoneyLine.MatchString(moneyLine(lines[i+1]))) {
			return true
		}
	}

	return false
}

// ActivityIsFresh: the message was sent within ActivityMaxAge.
func ActivityIsFresh(sent time.Time, now time.Time) bool {
	age := now.Sub(sent)

	return age <= ActivityMaxAge && age >= -activityClockSkew
}

// ActivityKey identifies one game message: the same message forwarded
// again — even at once, from two chats — has the same key and pays once.
// The text tells apart two messages sent within the same second.
func ActivityKey(userId uint, sent time.Time, text string, activity Activity) string {
	digest := sha256.Sum256([]byte(text))

	return fmt.Sprintf("activity:%d:%d:%s:%s", userId, sent.Unix(), hex.EncodeToString(digest[:8]), activity)
}
