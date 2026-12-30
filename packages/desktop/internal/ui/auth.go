package ui

import (
	"errors"
	"time"

	"cf-fs-desktop/internal/backend"

	"github.com/egoist/mygo"
)

func (a *App) applyAuth(session int64, connected bool, account backend.Account, instances []backend.Instance, err error) {
	a.winCtx.Post(func() {
		if a.session.Peek() != session {
			return
		}
		if errors.Is(err, backend.ErrUnauthorized) {
			a.handleRemoteError(err)
			return
		}
		status := authSignedOut
		if connected {
			status = authConnected
		}
		a.auth.Set(authState{status: status, account: account})
		if len(instances) > 0 {
			a.setInstances(instances)
		}
		if err != nil {
			a.handleRemoteError(err)
		}
		if !connected {
			return
		}
		if account.ID == "" {
			a.loadAccounts(true)
		}
	})
}

func (a *App) restoreAuth() {
	if a.auth.Peek().status == authConnected {
		return
	}
	session := a.session.Peek()
	go func() {
		connected, account, err := a.client.AuthStatus()
		var instances []backend.Instance
		if err == nil && connected && account.ID != "" {
			instances, err = a.client.ListInstances()
		}
		a.applyAuth(session, connected, account, instances, err)
	}()
}

func (a *App) signIn() {
	a.auth.Set(authState{status: authConnecting})
	session := a.session.Peek()
	go func() {
		fail := func(err error) {
			a.winCtx.Post(func() {
				if a.session.Peek() == session {
					a.auth.Set(authState{status: authSignedOut})
					a.handleRemoteError(err)
				}
			})
		}
		fetch := func() (connected bool, account backend.Account, instances []backend.Instance, err error) {
			connected, account, err = a.client.AuthStatus()
			if err == nil && connected && account.ID != "" {
				instances, err = a.client.ListInstances()
			}
			return
		}
		url, err := a.client.Login()
		if err != nil {
			fail(err)
			return
		}
		if url == "" {
			connected, account, instances, err := fetch()
			if err != nil {
				fail(err)
			} else if !connected {
				fail(errors.New(a.t("sign in is not complete")))
			} else {
				a.applyAuth(session, connected, account, instances, nil)
			}
			return
		}
		if err := mygo.Shell.OpenExternal(url); err != nil {
			fail(err)
			return
		}
		deadline := time.After(5 * time.Minute)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-deadline:
				fail(errors.New(a.t("Sign in timed out")))
				return
			case <-ticker.C:
				connected, account, instances, err := fetch()
				if connected || errors.Is(err, backend.ErrUnauthorized) {
					a.applyAuth(session, connected, account, instances, err)
					return
				}
			}
		}
	}()
}

func (a *App) loadAccounts(autoSelect bool) {
	session := a.session.Peek()
	var accounts []backend.Account
	a.runTask("accounts", func() error {
		var err error
		accounts, err = a.client.ListAccounts()
		return err
	}, func() {
		if a.session.Peek() != session {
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
		a.setModal(&modalState{kind: modalAccounts, accounts: accounts})
	})
}

func (a *App) selectAccount(account backend.Account) {
	session := a.session.Peek() + 1
	a.session.Set(session)
	var instances []backend.Instance
	a.runTask("select:"+account.ID, func() error {
		if err := a.client.SelectAccount(account); err != nil {
			return err
		}
		var err error
		instances, err = a.client.ListInstances()
		return err
	}, func() {
		if a.session.Peek() != session {
			return
		}
		a.auth.Set(authState{status: authConnected, account: account})
		a.instances.Set(nil)
		a.switchInstance("")
		a.setInstances(instances)
		a.setModal(nil)
	})
}

func (a *App) signOut(onClose func()) {
	a.session.Update(func(n int64) int64 { return n + 1 })
	a.runTask("signout", a.client.Logout, func() {
		onClose()
		a.auth.Set(authState{status: authSignedOut})
		a.instances.Set(nil)
		a.switchInstance("")
	})
}

func (a *App) handleRemoteError(err error) {
	if errors.Is(err, backend.ErrUnauthorized) {
		a.session.Update(func(n int64) int64 { return n + 1 })
		a.busy.Clear()
		a.auth.Set(authState{status: authSignedOut})
		a.instances.Set(nil)
		a.switchInstance("")
		a.setModal(nil)
		a.showError(a.t("Session expired. Sign in again."))
		return
	}
	a.showError(err.Error())
}
