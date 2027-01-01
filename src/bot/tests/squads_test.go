package tests

import (
	"fmt"
	"testing"
	"time"

	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/messageHandler/plain"
)

// squadProfile is a minimal profile of a player in squad code of the
// named fraction (fractionTag: the icon and name as the game writes them).
func squadProfile(name string, code string, fractionTag string) string {
	return fmt.Sprintf("%s (%s | 🔲%s)\n💻Уровень: 20\n💵Деньги: 5\n🔋Выносливость: 200 %%", name, code, fractionTag)
}

// sendProfile stores a profile from a fresh VK id (or vkId, when set) and
// returns that user.
func sendProfile(t *testing.T, vkId int, text string, sent time.Time) model.User {
	t.Helper()
	if (vkId == 0) {
		vkId = int(nextVkId.Add(1))
	}
	if response := plain.HandleProfile(text, vkId, sent); (!response.IsInserted) {
		t.Fatalf("profile not stored: %+v", response)
	}
	user := repository.FindOneUserByVkId(vkId)
	if (user == nil) {
		t.Fatal("no user")
	}

	return *user
}

func latestTeamId(t *testing.T, user model.User) uint {
	t.Helper()
	profile, err := repository.FindLastProfileByVkId(user.VkId)
	if (err != nil || profile.TeamId == nil) {
		t.Fatalf("profile = %+v, err = %v", profile, err)
	}

	return *profile.TeamId
}

func rosterHas(t *testing.T, teamId uint, user model.User) bool {
	t.Helper()
	profiles, err := repository.FindLatestProfilesForTeam(teamId)
	if (err != nil) {
		t.Fatal(err)
	}
	for _, profile := range profiles {
		if (profile.UserId == user.Id) {
			return true
		}
	}

	return false
}

// randomCode: a two-letter squad code unlikely to be in use yet.
func randomCode() string {
	n := nextVkId.Add(1)
	return string([]byte{byte('A' + n%26), byte('A' + (n/26)%26)})
}

func TestSameSquadCodeInTwoFractionsStaysApart(t *testing.T) {
	code := randomCode()
	sent := time.Now().Add(-time.Minute)
	ours := sendProfile(t, 0, squadProfile("Svoy", code, "🈵Huǒqiáng"), sent)
	theirs := sendProfile(t, 0, squadProfile("Chuzhoy", code, "💠Aegis"), sent)

	ourTeam, theirTeam := latestTeamId(t, ours), latestTeamId(t, theirs)
	if (ourTeam == theirTeam) {
		t.Fatal("the same code in two fractions must make two squads")
	}
	for teamId, fraction := range map[uint]string{ourTeam: "Huǒqiáng", theirTeam: "Aegis"} {
		team, err := repository.FindOneTeamById(teamId)
		var want model.Fraction
		database.GetDb().Where("name = ?", fraction).First(&want)
		if (err != nil || team.FractionId != want.Id || team.Code != code) {
			t.Fatalf("team %d = %+v, want fraction %s", teamId, team, fraction)
		}
	}
	if (rosterHas(t, ourTeam, theirs) || rosterHas(t, theirTeam, ours)) {
		t.Fatal("a squad must not list the other fraction's player")
	}
	if (!rosterHas(t, ourTeam, ours) || !rosterHas(t, theirTeam, theirs)) {
		t.Fatal("each squad must list its own player")
	}

	// A second squad with the code in the same fraction is refused.
	var fraction model.Fraction
	database.GetDb().Where("name = ?", "Huǒqiáng").First(&fraction)
	if err := repository.CreateTeam(&model.Team{Code: code, FractionId: fraction.Id}); (err == nil) {
		t.Fatal("a duplicate code within a fraction must be refused")
	}
}

func TestMovingToAnotherFractionDropsTheOverride(t *testing.T) {
	sent := time.Now().Add(-time.Hour)
	player := sendProfile(t, 0, squadProfile("Perebezhchik", randomCode(), "🈵Huǒqiáng"), sent)
	helper := sendProfile(t, 0, squadProfile("Kapitan", randomCode(), "🈵Huǒqiáng"), sent)
	overrideTeam := latestTeamId(t, helper)
	if err := repository.SetUserSquadOverride(&player, &overrideTeam); (err != nil) {
		t.Fatal(err)
	}
	if (!rosterHas(t, overrideTeam, player)) {
		t.Fatal("an override must put the player on the squad")
	}

	// A profile from the same fraction keeps the override.
	sendProfile(t, int(player.VkId), squadProfile("Perebezhchik", randomCode(), "🈵Huǒqiáng"), sent.Add(time.Minute))
	if user := repository.FindOneUserByVkId(int(player.VkId)); (user.SquadOverrideId == nil || *user.SquadOverrideId != overrideTeam) {
		t.Fatal("a profile from the same fraction must keep the override")
	}

	// One from another fraction drops it, and the old squad stops listing them.
	sendProfile(t, int(player.VkId), squadProfile("Perebezhchik", randomCode(), "💠Aegis"), sent.Add(2*time.Minute))
	if user := repository.FindOneUserByVkId(int(player.VkId)); (user.SquadOverrideId != nil) {
		t.Fatalf("override = %d, want none", *user.SquadOverrideId)
	}
	if (rosterHas(t, overrideTeam, player)) {
		t.Fatal("the old fraction's squad must not list a player who moved")
	}
}

// An override left over from before the fix (or set by hand) must not
// show the player's new fraction's profile either.
func TestLeftoverOverrideDoesNotShowAnotherFractionsProfile(t *testing.T) {
	sent := time.Now().Add(-time.Hour)
	player := sendProfile(t, 0, squadProfile("Staryi", randomCode(), "🈵Huǒqiáng"), sent)
	squadId := latestTeamId(t, player)

	var aegis model.Fraction
	database.GetDb().Where("name = ?", "Aegis").First(&aegis)
	moved := model.Profile{UserId: player.Id, FractionId: aegis.Id, Username: "Staryi", MessageDate: sent.Add(time.Minute)}
	if err := database.GetDb().Create(&moved).Error; (err != nil) {
		t.Fatal(err)
	}
	if err := repository.SetUserSquadOverride(&player, &squadId); (err != nil) {
		t.Fatal(err)
	}

	if (rosterHas(t, squadId, player)) {
		t.Fatal("a player whose latest profile is from another fraction must not be listed")
	}
}
