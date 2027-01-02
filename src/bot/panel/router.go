package panel

import (
	"net/http"

	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/handlers"
	"jiqiren/bot/panel/static"

	"github.com/SevereCloud/vksdk/v2/api"
	"github.com/go-chi/chi/v5"
)

func SetVK(client *api.VK) {
	handlers.SetVK(client)
}

// securityHeaders: the panel is never meant to be framed (its target/
// token forms would be clickjacking material) or sniffed into another
// content type, and it shouldn't leak its URLs to third-party sites.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func NewRouter() chi.Router {
	r := chi.NewRouter()
	r.Use(securityHeaders)

	r.Handle("/static/*", http.StripPrefix("/static", cacheStatic(http.FileServerFS(static.Files))))

	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth)

		r.Get("/", handlers.Dashboard)

		r.Post("/logout", handlers.Logout)

		r.Post("/target", handlers.SetTarget)

		r.Get("/squads/new", handlers.NewSquadForm)
		r.Post("/squads", handlers.CreateSquad)
		r.Get("/squads/{code}", handlers.SquadPage)
		r.Get("/squads/{code}/rename", handlers.RenameSquadForm)
		r.Post("/squads/{code}/rename", handlers.RenameSquad)
		r.Post("/squads/{code}/delete", handlers.DeleteSquad)

		r.Get("/squads/{code}/token", handlers.SquadTokenForm)
		r.Post("/squads/{code}/token", handlers.SetSquadToken)
		r.Post("/squads/{code}/unbind-chat", handlers.UnbindSquadChat)

		r.Post("/squads/{code}/members", handlers.AddSquadMemberOverride)
		r.Post("/squads/{code}/members/{vk_id}/remove", handlers.RemoveSquadMemberOverride)
		r.Post("/squads/{code}/members/{vk_id}/freeze", handlers.FreezeSquadMember)
		r.Post("/squads/{code}/members/{vk_id}/thaw", handlers.ThawSquadMember)

		r.Get("/squads/{code}/battles", handlers.BattleArchive)
		r.Get("/squads/{code}/battles/{date}", handlers.BattleDetails)

		r.Get("/squads/{code}/schedule", handlers.SquadSchedule)
		r.Get("/squads/{code}/schedule/new", handlers.NewScheduledMessageForm)
		r.Post("/squads/{code}/schedule", handlers.CreateScheduledMessage)
		r.Get("/squads/{code}/schedule/{id}/edit", handlers.EditScheduledMessageForm)
		r.Post("/squads/{code}/schedule/{id}/edit", handlers.EditScheduledMessage)
		r.Post("/squads/{code}/schedule/{id}/delete", handlers.DeleteScheduledMessage)

		r.Get("/squads/{code}/targets", handlers.SquadPlannedTargetList)
		r.Get("/squads/{code}/targets/new", handlers.NewSquadPlannedTargetForm)
		r.Post("/squads/{code}/targets", handlers.CreateSquadPlannedTarget)
		r.Get("/squads/{code}/targets/{id}/edit", handlers.EditSquadPlannedTargetForm)
		r.Post("/squads/{code}/targets/{id}/edit", handlers.EditSquadPlannedTarget)
		r.Post("/squads/{code}/targets/{id}/delete", handlers.DeleteSquadPlannedTarget)

		r.Get("/players/{vk_id}", handlers.PlayerPage)

		r.Get("/profile", handlers.MyProfile)
		r.Get("/profile/experience", handlers.ProfileExperienceChart)
		r.Get("/profile/history", handlers.ProfileHistory)
		r.Post("/profile/history/{id}/hide", handlers.HideProfile)
		r.Post("/profile/history/{id}/restore", handlers.RestoreProfile)
		r.Get("/profile/inventory", handlers.ProfileInventory)

		r.Get("/casino", handlers.CasinoProfile)
		r.Get("/casino/roulette", handlers.RoulettePage)
		r.Post("/casino/roulette/spin", handlers.RouletteSpin)
		r.Get("/casino/slots", handlers.SlotsPage)
		r.Post("/casino/slots/spin", handlers.SlotsSpin)
		r.Get("/casino/lottery", handlers.LotteryPage)
		r.Post("/casino/lottery/buy", handlers.LotteryBuy)
		r.Get("/casino/bingo", handlers.BingoPage)
		r.Post("/casino/bingo/play", handlers.BingoPlay)
		r.Get("/casino/crypto", handlers.CryptoPage)
		r.Get("/casino/crypto/prices", handlers.CryptoPrices)
		r.Get("/casino/crypto/chart", handlers.CryptoChart)
		r.Get("/casino/crypto/leverage", handlers.LeverageList)
		r.Post("/casino/crypto/leverage/open", handlers.LeverageOpen)
		r.Post("/casino/crypto/leverage/close", handlers.LeverageClose)
		r.Post("/casino/crypto/trade", handlers.CryptoTrade)
		r.Get("/casino/crypto/options", handlers.OptionState)
		r.Post("/casino/crypto/options/bet", handlers.OptionBet)
		r.Get("/casino/top", handlers.CasinoTop)

		r.Get("/fraction", handlers.FractionPage)
		r.Get("/fraction/token", handlers.FractionTokenForm)
		r.Post("/fraction/token", handlers.SetFractionToken)
		r.Get("/fraction/message", handlers.FractionMessageForm)
		r.Post("/fraction/message", handlers.SetFractionMessage)
		r.Get("/fraction/settings", handlers.FractionSettingsForm)
		r.Post("/fraction/settings", handlers.SetFractionReadinessSettings)
		r.Post("/fraction/casino-activity", handlers.SetFractionCasinoActivity)
		r.Get("/fraction/battles", handlers.FractionBattles)
		r.Get("/fraction/battles/{date}", handlers.FractionBattleDay)
		r.Get("/fraction/budget", handlers.BudgetPage)
		r.Get("/fraction/budget/actual", handlers.BudgetActual)
		r.Get("/fraction/budget/chart", handlers.BudgetChart)

		r.Get("/fraction/targets", handlers.FractionPlannedTargetList)
		r.Get("/fraction/targets/new", handlers.NewFractionPlannedTargetForm)
		r.Post("/fraction/targets", handlers.CreateFractionPlannedTarget)
		r.Get("/fraction/targets/{id}/edit", handlers.EditFractionPlannedTargetForm)
		r.Post("/fraction/targets/{id}/edit", handlers.EditFractionPlannedTarget)
		r.Post("/fraction/targets/{id}/delete", handlers.DeleteFractionPlannedTarget)

		r.Get("/managers", handlers.ManagerList)
		r.Post("/managers", handlers.CreateManager)
		r.Get("/managers/{vk_id}/edit", handlers.EditManagerForm)
		r.Post("/managers/{vk_id}/edit", handlers.EditManager)
		r.Post("/managers/{vk_id}/delete", handlers.DeleteManager)

		r.Get("/audit", handlers.AuditLog)

		r.Get("/settings", handlers.SettingsIndex)
		r.Post("/settings/theme", handlers.SetTheme)
		r.Post("/settings/sessions/end-all", handlers.EndAllSessions)
	})

	return r
}

// cacheStatic lets a browser (or a proxy) keep a static file for good when
// it's asked for by the current version (?v=static.Version — a new deploy
// changes the URL), and makes it check back every time otherwise.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Query().Get("v") == static.Version) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}
