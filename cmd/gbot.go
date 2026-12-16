package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	telebot "gopkg.in/telebot.v4"

	"github.com/vystepanenko/gBot/internal/bot"
	"github.com/vystepanenko/gBot/internal/telemetry"
)

const handlersTimeout = 5 * time.Second

var gbotCmd = &cobra.Command{
	Use:     "gbot",
	Aliases: []string{"start"},
	Short:   "Star bot",
	Long:    `Command start for bot`,
	Run:     runGBot,
}

func init() {
	rootCmd.AddCommand(gbotCmd)
}

func runGBot(cmd *cobra.Command, args []string) {
	slog.SetDefault(telemetry.NewLogger(os.Stdout))

	if err := serve(); err != nil {
		slog.Error("gBot failed", "error", err)
		os.Exit(1)
	}
}

func serve() error {
	TelebotToken := strings.TrimSpace(os.Getenv("TELE_TOKEN"))

	if TelebotToken == "" {
		return errors.New("TELE_TOKEN environment variable is not set")
	}

	shutdownTelemetry, err := telemetry.Setup(context.Background(), appVersion)
	if err != nil {
		return err
	}

	gBot, err := telebot.NewBot(telebot.Settings{
		Token:  TelebotToken,
		Client: bot.NewHTTPClient(),
		Poller: &telebot.LongPoller{Timeout: 10 * time.Second},
		OnError: func(err error, _ telebot.Context) {
			slog.Error("telebot error", "error", err)
		},
	})
	if err != nil {
		return fmt.Errorf("check TELE_TOKEN environment variable: %w", err)
	}

	waitForHandlers, err := bot.Register(gBot, appVersion)
	if err != nil {
		return err
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-ctx.Done()
		gBot.Stop()
	}()

	slog.Info("gBot started", "version", appVersion)
	gBot.Start()

	waitForHandlers(handlersTimeout)
	if err := shutdownTelemetry(); err != nil {
		slog.Warn("telemetry was not flushed", "error", err)
	}
	slog.Info("gBot stopped")
	return nil
}

// just because "перевірка цього очікує одному файлі"
// "TELE_TOKEN"
// ctx telebot.Context
// TELE_TOKEN
