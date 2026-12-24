package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/contrib/middleware/ratelimit"
	"github.com/gotd/td/session"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"golang.org/x/time/rate"
)

var ErrNotAuthenticated = errors.New("Telegram session is not authorized; run huntroom setup")
var ErrSessionRevoked = errors.New("the Telegram session was revoked and has been removed; run `huntroom setup` again")
var ErrRegistrationRefused = errors.New("HuntRoom will not sign up a new Telegram account")

type Client struct {
	APIID       int
	APIHash     string
	SessionPath string
}

func NewClient(apiID int, apiHash, sessionPath string) *Client {
	return &Client{APIID: apiID, APIHash: apiHash, SessionPath: sessionPath}
}

func (c *Client) options() gotd.Options {
	return gotd.Options{
		SessionStorage: &session.FileStorage{Path: c.SessionPath},
		Device: gotd.DeviceConfig{
			DeviceModel:   "HuntRoom",
			SystemVersion: "Go",
			AppVersion:    "1.0.0",
		},
		Middlewares: []gotd.Middleware{
			floodwait.NewSimpleWaiter().WithMaxRetries(3).WithMaxWait(60 * time.Second),
			ratelimit.New(rate.Limit(2), 1),
		},
	}
}

func (c *Client) Run(ctx context.Context, authenticate bool, prompter AuthPrompter, fn func(context.Context, API) error) error {
	if c.APIID <= 0 || c.APIHash == "" || c.SessionPath == "" {
		return errors.New("Telegram API credentials or session path are missing; run huntroom setup")
	}
	if !authenticate {
		if _, err := os.Stat(c.SessionPath); errors.Is(err, os.ErrNotExist) {
			return ErrNotAuthenticated
		} else if err != nil {
			return fmt.Errorf("inspect Telegram session file: %w", err)
		}
	}
	client := gotd.NewClient(c.APIID, c.APIHash, c.options())
	err := client.Run(ctx, func(runCtx context.Context) error {
		raw := tg.NewClient(client)
		var premium bool
		if authenticate {
			if prompter == nil {
				return errors.New("interactive login is unavailable")
			}
			flow := auth.NewFlow(&userAuthenticator{prompter: prompter}, auth.SendCodeOptions{})
			if err := client.Auth().IfNecessary(runCtx, flow); err != nil {
				return err
			}
			status, err := client.Auth().Status(runCtx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				return ErrNotAuthenticated
			}
			premium = status.User != nil && status.User.Premium
		} else {
			users, err := raw.UsersGetUsers(runCtx, []tg.InputUserClass{&tg.InputUserSelf{}})
			if err != nil {
				if isDeadSession(err) {
					return err
				}
				if auth.IsUnauthorized(err) {
					return ErrNotAuthenticated
				}
				return err
			}
			user, ok := tg.UserClassArray(users).FirstAsNotEmpty()
			if !ok {
				return ErrNotAuthenticated
			}
			premium = user.Premium
		}
		return fn(runCtx, &rpc{client: raw, premium: premium})
	})
	if fileErr := os.Chmod(c.SessionPath, 0o600); fileErr != nil && !errors.Is(fileErr, os.ErrNotExist) && err == nil {
		err = fmt.Errorf("secure Telegram session file: %w", fileErr)
	}
	if isDeadSession(err) {
		return handleDeadSession(c.SessionPath, err)
	}
	return err
}

func (c *Client) Logout(ctx context.Context) error {
	var logoutErr error
	if _, err := os.Stat(c.SessionPath); err == nil {
		client := gotd.NewClient(c.APIID, c.APIHash, c.options())
		logoutErr = client.Run(ctx, func(runCtx context.Context) error {
			status, err := client.Auth().Status(runCtx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				return nil
			}
			_, err = tg.NewClient(client).AuthLogOut(runCtx)
			return err
		})
	} else if !errors.Is(err, os.ErrNotExist) {
		logoutErr = fmt.Errorf("inspect Telegram session file: %w", err)
	}
	if errors.Is(logoutErr, context.Canceled) {
		return logoutErr
	}
	removeErr := os.Remove(c.SessionPath)
	if errors.Is(removeErr, os.ErrNotExist) {
		removeErr = nil
	}
	return errors.Join(logoutErr, removeErr)
}

func handleDeadSession(sessionPath string, cause error) error {
	removeErr := os.Remove(sessionPath)
	if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return fmt.Errorf("the Telegram session was revoked, but could not be removed (%w); delete %s and run `huntroom setup` again", removeErr, sessionPath)
	}
	return fmt.Errorf("%w (%v)", ErrSessionRevoked, cause)
}

func isDeadSession(err error) bool {
	return tgerr.Is(err, "AUTH_KEY_UNREGISTERED", "SESSION_REVOKED")
}

type userAuthenticator struct {
	prompter AuthPrompter
	phone    string
}

func (a *userAuthenticator) Phone(ctx context.Context) (string, error) {
	phone, err := a.prompter.Phone(ctx)
	if err == nil {
		a.phone = phone
	}
	return phone, err
}

func (a *userAuthenticator) Code(ctx context.Context, _ *tg.AuthSentCode) (string, error) {
	return a.prompter.Code(ctx, a.phone)
}

func (a *userAuthenticator) Password(ctx context.Context) (string, error) {
	return a.prompter.Password(ctx)
}

func (*userAuthenticator) AcceptTermsOfService(context.Context, tg.HelpTermsOfService) error {
	return ErrRegistrationRefused
}

func (*userAuthenticator) SignUp(context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, ErrRegistrationRefused
}
