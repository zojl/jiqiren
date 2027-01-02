package auth

import (
	"net/http"

	"jiqiren/bot/audit"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
)

// loginDestinations: where a login link may land, by its `to` param
// ("…/?login=CODE&to=casino"). Only these fixed paths — never a URL taken
// from the link — so a login link can't be made to send anyone elsewhere.
var loginDestinations = map[string]string{
	"casino": "/panel/casino",
}

// LoginDestination is the panel path a login link's `to` leads to; the
// panel's start page for anything unknown.
func LoginDestination(to string) string {
	if path, ok := loginDestinations[to]; (ok) {
		return path
	}

	return "/panel"
}

// IsLoginDestination: to names a known destination.
func IsLoginDestination(to string) bool {
	_, ok := loginDestinations[to]
	return ok
}

// HandleLoginRedirect is called from the root GET handler when a `login`
// query param is present. It consumes the PIN (one-time use) and issues a
// session cookie before redirecting into the panel — to the page the
// link's `to` names, if any (see LoginDestination).
func HandleLoginRedirect(w http.ResponseWriter, r *http.Request, code string) {
	destination := LoginDestination(r.URL.Query().Get("to"))

	user, err := repository.FindOneUserByLoginCode(code)
	if (err != nil) {
		// A stale/already-used login link is not an error for someone who's
		// already logged in — just let them through on their existing session.
		if (HasValidSession(r)) {
			http.Redirect(w, r, destination, http.StatusFound)
			return
		}

		http.Error(w, "Invalid or expired code / 验证码无效或已过期", http.StatusUnauthorized)
		return
	}

	if err := IssueSession(w, user); err != nil {
		http.Error(w, "Ошибка создания сессии", http.StatusInternalServerError)
		return
	}

	repository.ClearUserLoginCode(user)

	// The audit log is a per-fraction record of manager actions — a plain
	// player's login has no place in it.
	if manager, managerErr := repository.FindOneManagerByVkId(user.VkId); (managerErr == nil) {
		audit.Record(manager.FractionId, manager.Id, model.AuditActionLogin, "вход в панель")
	}

	http.Redirect(w, r, destination, http.StatusFound)
}
