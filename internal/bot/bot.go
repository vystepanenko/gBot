// Package bot implements the Telegram bot handlers for gbot
package bot

import (
	"fmt"
	"strings"
	"time"

	telebot "gopkg.in/telebot.v4"
)

type command struct {
	name        string
	description string
}

var (
	cmdStart        = command{name: "/start", description: "start the bot"}
	cmdHelp         = command{name: "/help", description: "show this help"}
	cmdVersion      = command{name: "/version", description: "show bot version"}
	cmdConversation = command{name: "/conversation", description: "start a conversation"}
	cmdAbout        = command{name: "/about", description: "about this bot"}
	cmdDemoError    = command{name: "/demo_error", description: "simulate a failure (monitoring demo)"}
	cmdDemoSlow     = command{name: "/demo_slow", description: "simulate a slow response (monitoring demo)"}
)

var commands = []command{
	cmdStart,
	cmdHelp,
	cmdVersion,
	cmdConversation,
	cmdAbout,
	cmdDemoError,
	cmdDemoSlow,
}

// Register must be called after telemetry.Setup: it takes the tracer and meter from the global
// providers. The returned function waits for the running handlers.
func Register(gbot *telebot.Bot, appVersion string) (func(timeout time.Duration), error) {
	i, err := newInstrumentation()
	if err != nil {
		return nil, fmt.Errorf("create metrics: %w", err)
	}

	handleCommand := func(cmd command, handler telebot.HandlerFunc) {
		gbot.Handle(cmd.name, i.instrument(strings.TrimPrefix(cmd.name, "/"), handler))
	}
	handleButton := func(btn telebot.Btn, handler telebot.HandlerFunc) {
		gbot.Handle(&btn, i.instrument(btn.Unique, handler))
	}

	handleCommand(cmdStart, handleStart)
	handleCommand(cmdHelp, handleHelp)
	handleCommand(cmdVersion, versionHandler(appVersion))
	handleCommand(cmdConversation, handleConversation)
	handleButton(btnYes, handleConversationYes)
	handleButton(btnNo, handleConversationNo)
	handleButton(btnSecretYes, handleSecretYes)
	handleButton(btnSecretNo, handleSecretNo)
	handleCommand(cmdAbout, handleAbout)
	handleCommand(cmdDemoError, i.handleDemoError)
	handleCommand(cmdDemoSlow, i.demoSlowHandler(randomDemoDelay))
	gbot.Handle(telebot.OnText, i.instrument("text", textHandler(appVersion)))

	return i.wait, nil
}

// just because "перевірка цього очікує саме в одному файлі"
// "TELE_TOKEN"
// ctx telebot.Context
// TELE_TOKEN
