package ui

import (
	"errors"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
)

func (a *App) bootstrap() {
	if a.connection.Peek() == "Connected" {
		return
	}
	session := a.session
	go func() {
		authenticated, account, err := a.client.AuthStatus()
		var instances []backend.Instance
		if err == nil && authenticated && account.ID != "" {
			instances, err = a.client.ListInstances()
		}
		if errors.Is(err, backend.ErrUnauthorized) {
			authenticated, account = false, backend.Account{}
		}
		a.winCtx.Post(func() {
			if a.session != session {
				return
			}
			a.account = account
			if authenticated {
				a.connection.Set("Connected")
			} else {
				a.connection.Set("Sign in")
			}
			if len(instances) > 0 {
				a.setInstances(instances)
			}
			if err != nil {
				a.handleRemoteError(err)
			}
			if authenticated {
				if account.ID == "" {
					a.loadAccounts(true)
				} else {
					a.loadSelected()
				}
			}
		})
	}()
}

func (a *App) signIn() {
	a.connection.Set("Connecting")
	session := a.session
	go func() {
		complete := func(account backend.Account, instances []backend.Instance, err error) {
			a.winCtx.Post(func() {
				if a.session != session {
					return
				}
				if errors.Is(err, backend.ErrUnauthorized) {
					a.handleRemoteError(err)
					return
				}
				a.account = account
				a.connection.Set("Connected")
				if len(instances) > 0 {
					a.setInstances(instances)
				}
				if err != nil {
					a.handleRemoteError(err)
				}
				if account.ID == "" {
					a.loadAccounts(true)
				} else {
					a.loadSelected()
				}
			})
		}
		url, err := a.client.Login()
		if err == nil && url == "" {
			connected, account, statusErr := a.client.AuthStatus()
			var instances []backend.Instance
			if statusErr == nil && connected && account.ID != "" {
				instances, statusErr = a.client.ListInstances()
			}
			if statusErr == nil && connected {
				complete(account, instances, statusErr)
				return
			}
			err = statusErr
			if err == nil {
				err = errors.New(a.t("sign in is not complete"))
			}
		} else if err == nil {
			err = mygo.Shell.OpenExternal(url)
		}
		if err != nil {
			a.winCtx.Post(func() {
				if a.session != session {
					return
				}
				a.connection.Set("Sign in")
				a.handleRemoteError(err)
			})
			return
		}
		deadline := time.After(5 * time.Minute)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-deadline:
				a.winCtx.Post(func() {
					if a.session != session {
						return
					}
					a.connection.Set("Sign in")
					a.showError(a.t("Sign in timed out"))
				})
				return
			case <-ticker.C:
				connected, account, err := a.client.AuthStatus()
				if errors.Is(err, backend.ErrUnauthorized) {
					a.winCtx.Post(func() {
						if a.session == session {
							a.handleRemoteError(err)
						}
					})
					return
				}
				if err != nil || !connected {
					continue
				}
				var instances []backend.Instance
				if account.ID != "" {
					instances, err = a.client.ListInstances()
				}
				complete(account, instances, err)
				return
			}
		}
	}()
}

func (a *App) loadAccounts(autoSelect bool) {
	session := a.session
	var accounts []backend.Account
	a.run("accounts", func() error {
		var err error
		accounts, err = a.client.ListAccounts()
		return err
	}, func() {
		if a.session != session {
			return
		}
		if len(accounts) == 0 {
			a.showError(a.t("No Cloudflare accounts found"))
			return
		}
		if autoSelect && len(accounts) == 1 {
			a.selectAccount(accounts[0])
			return
		}
		a.accounts = accounts
		a.show("accounts")
	})
}

func (a *App) selectAccount(account backend.Account) {
	a.session++
	session := a.session
	var instances []backend.Instance
	a.run("select:"+account.ID, func() error {
		if err := a.client.SelectAccount(account); err != nil {
			return err
		}
		var err error
		instances, err = a.client.ListInstances()
		return err
	}, func() {
		if a.session != session {
			return
		}
		a.account = account
		a.connection.Set("Connected")
		a.instances.Set(nil)
		a.selectedInstance.Set("")
		a.path.Set("/")
		a.entries.Set(nil)
		a.selectedFiles.Clear()
		a.setInstances(instances)
		a.show("")
		a.loadSelected()
	})
}

func (a *App) signOut(onClose func()) {
	a.session++
	a.run("signout", func() error {
		return a.client.Logout()
	}, func() {
		if onClose != nil {
			onClose()
		}
		a.account = backend.Account{}
		a.connection.Set("Sign in")
		a.instances.Set(nil)
		a.selectedInstance.Set("")
		a.path.Set("/")
		a.entries.Set(nil)
		a.selectedFiles.Clear()
	})
}

func (a *App) handleRemoteError(err error) {
	if errors.Is(err, backend.ErrUnauthorized) {
		a.session++
		a.busy.Clear()
		a.account = backend.Account{}
		a.connection.Set("Sign in")
		a.instances.Set(nil)
		a.selectedInstance.Set("")
		a.path.Set("/")
		a.entries.Set(nil)
		a.selectedFiles.Clear()
		a.show("")
		a.showError(a.t("Session expired. Sign in again."))
		return
	}
	a.showError(err.Error())
}
