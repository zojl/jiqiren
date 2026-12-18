package main

import (
    "context"
    "log"
    "net/http"
    "os"
    "strings"
    "time"

    "jiqiren/bot/battletime"
    "jiqiren/bot/messageHandler"
    "jiqiren/bot/database"
    "jiqiren/bot/panel"
    "jiqiren/bot/panel/auth"
    "jiqiren/bot/scheduler"

    "github.com/SevereCloud/vksdk/v2/api"
    "github.com/SevereCloud/vksdk/v2/events"
    "github.com/SevereCloud/vksdk/v2/callback"
)

func main() {
    // Everything the bot does is in MSK; the runtime image has no tzdata and
    // runs in UTC, so make MSK the process-wide local zone — log timestamps
    // and any stray .Local() / time.Now() formatting then read in MSK too.
    time.Local = battletime.Moscow

    token := os.Getenv("TOKEN")
    prefix := os.Getenv("PREFIX")
    vk := api.NewVK(token)
    panel.SetVK(vk)
    scheduler.SetVK(vk)

    if err := auth.ValidateConfig(); err != nil {
        log.Fatal(err)
    }

    database.Init()
    scheduler.Start()

    // get information about the group
    _, err := vk.GroupsGetByID(nil)
    if err != nil {
        log.Fatal(err)
    }

    cb := callback.NewCallback()
    cb.ConfirmationKey = os.Getenv("CALLBACK_RESPONSE")
    cb.SecretKey = os.Getenv("CALLBACK_SECRET")

    cb.MessageNew(func(_ context.Context, obj events.MessageNewObject) {
        if (os.Getenv("ENV") == "dev") {
            log.Printf("%+v\n", obj)
        }

        if (strings.HasPrefix(obj.Message.Text, prefix)) {
            messageHandler.HandleCommand(&obj, vk)
        } else {
            messageHandler.HandlePlain(obj, vk)
        }
    })

    cb.MessageEvent(func(_ context.Context, obj events.MessageEventObject) {
        if (os.Getenv("ENV") == "dev") {
            log.Printf("%+v\n", obj)
        }

        messageHandler.HandleMessageEvent(obj, vk)
    })

    mux := http.NewServeMux()
    mux.Handle("/panel/", http.StripPrefix("/panel", panel.NewRouter()))

    // Login links are always "https://.../?login=CODE" (root path), regardless
    // of where CALLBACK_URL points the VK webhook — the two must not be coupled.
    rootGet := func(w http.ResponseWriter, r *http.Request) {
        if code := r.URL.Query().Get("login"); code != "" {
            auth.HandleLoginRedirect(w, r, code)
            return
        }

        if (auth.HasValidSession(r)) {
            http.Redirect(w, r, "/panel", http.StatusFound)
        } else {
            w.Header().Set("Content-Type", "text/plain; charset=utf-8")
            w.Write([]byte("机器人 | Jīqìrén"))
        }
    }

    callbackPath := os.Getenv("CALLBACK_URL")
    if (callbackPath == "/") {
        mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
            if (r.Method == http.MethodGet) {
                rootGet(w, r)
                return
            }

            cb.HandleFunc(w, r)
        })
    } else {
        mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
            if (r.Method != http.MethodGet) {
                http.NotFound(w, r)
                return
            }

            rootGet(w, r)
        })
        mux.HandleFunc(callbackPath, cb.HandleFunc)
    }

    log.Println("Starting Web Server")
    if err := http.ListenAndServe(":" + os.Getenv("CALLBACK_PORT"), mux); err != nil {
        log.Fatal(err)
    }
}
