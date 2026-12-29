// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"reflect"
	"regexp"
	"sort"
	"testing"

	"gopmgr/internal/users"
)

// sessionFree lists the bound App methods a caller may use with nobody
// signed in, and why. Every other bound method must refuse such a caller
// before it reads or changes anything. The sweep below checks both lists
// against the App's exported methods, so a new method is refused by
// default until it is added here with a reason (the pre-sign-in ListUsers
// leak fixed in #94 was a method nobody had classified).
var sessionFree = map[string]string{
	// Signing in, first run and recovery. Each takes credentials and is
	// proved below to refuse an anonymous caller with well-formed ones.
	"Login":                 "signs in; checks the password",
	"CreateAccount":         "first-run account only; the user store refuses anonymous callers once an account exists",
	"CompleteFirstSignIn":   "checks the temporary password before changing it",
	"ResetWithRecoveryCode": "checks a recovery code before changing the password",
	"AccountSetup":          "tells the sign-in screen whether accounts and an administrator exist",
	"HasAnyAdmin":           "tells the sign-in screen whether an administrator exists",
	"CurrentUser":           "returns nil when nobody is signed in",

	// Ending state: with nobody signed in there is nothing to end.
	"Logout":                  "signs out",
	"CloseProject":            "closes the open project, if any",
	"AdminStopUserData":       "ends administrator access, if any",
	"DismissOpenProjectCheck": "drops the open-project warning, if any",
	"DiscardRecoveryCodes":    "drops pending recovery codes, if any",
	"StopSimulations":         "stops running simulations, if any",
	"StopWaitingWork":         "stops work that waits for its turn, if any",

	// The application shell.
	"EnableNativeCloseGuard": "window close handling",
	"CompleteNativeClose":    "window close handling",
	"CheckLatestVersion":     "reads the public update manifest",
	"QuitToInstallUpdate":    "quits only when an update was downloaded",
	"GenerateBugReport":      "writes a report of the operating-system user's own log and returns its path",
	"OpenLogsFolder":         "opens the operating-system user's own log folder",

	// Catalogs built into the program, and computation on the caller's own
	// arguments. None reads an account or a project.
	"AgileEnabled":              "reads a display flag, set from the project when one opens",
	"GetDefaultFont":            "built-in catalog",
	"ListFonts":                 "built-in catalog plus the signed-in user's fonts, none when signed out",
	"ListChartKinds":            "built-in catalog",
	"ListDocumentKinds":         "built-in catalog",
	"ListReportProfiles":        "built-in catalog",
	"ListCalendarPolicies":      "built-in catalog",
	"LaunchpadEvaluate":         "evaluates the caller's answers",
	"SigmaCalculateCapability":  "computes on the caller's data",
	"SigmaCalculateDescriptive": "computes on the caller's data",
	"SigmaCalculatePareto":      "computes on the caller's data",
}

// refusal matches the errors that refuse a caller for having no session or
// no project. With nobody signed in no project can be open: signing out
// closes it in the same locked step (clearSessionLocked), which the
// after-sign-out state below exercises.
var refusal = regexp.MustCompile(`not signed in|no project open|no signed-in project open|administrator privileges required`)

// signedOutStates are the ways an App comes to have nobody signed in.
var signedOutStates = map[string]func(t *testing.T) *App{
	// Accounts exist; nobody has signed in since the app started.
	"never signed in": func(t *testing.T) *App {
		app := newAdminTestApp(t)
		if _, err := app.CreateAccount("alice", "Alice", escrowTestPassword, true); err != nil {
			t.Fatalf("CreateAccount(alice): %v", err)
		}
		if err := app.Logout(); err != nil {
			t.Fatalf("Logout: %v", err)
		}
		return app
	},
	// Bob had a project with charts, costs and documents open, then signed out.
	"after signing out": func(t *testing.T) *App {
		app, _ := viewerFixtureApp(t)
		if err := app.Logout(); err != nil {
			t.Fatalf("Logout: %v", err)
		}
		return app
	},
}

// withWindowContext gives app a context and a native runtime that is not
// ready, so a method that would open a dialog before checking the session
// reports "not ready" instead of a refusal, and no window ever opens.
func withWindowContext(app *App) *App {
	app.ctx = context.Background()
	app.native = newWailsRuntime()
	return app
}

func TestEveryBoundMethodRefusesACallerWhoIsNotSignedIn(t *testing.T) {
	appType := reflect.TypeOf(&App{})
	bound := map[string]bool{}
	var methods []reflect.Method
	for i := range appType.NumMethod() {
		m := appType.Method(i)
		bound[m.Name] = true
		if _, free := sessionFree[m.Name]; !free {
			methods = append(methods, m)
		}
	}
	var stale []string
	for name := range sessionFree {
		if !bound[name] {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("sessionFree names methods the App no longer has: %v", stale)
	}

	// Not parallel: some methods touch process-wide state (agile.PackEnabled).
	for state, setup := range signedOutStates {
		t.Run(state, func(t *testing.T) {
			// One App for every method: a method that signs someone in or
			// opens a project fails the check after its own call, before
			// the next method runs on the changed App.
			app := withWindowContext(setup(t))
			for _, m := range methods {
				args := []reflect.Value{reflect.ValueOf(app)}
				for j := 1; j < m.Type.NumIn(); j++ {
					args = append(args, reflect.Zero(m.Type.In(j)))
				}
				err := callForError(t, m, args)
				if err == nil || !refusal.MatchString(err.Error()) {
					t.Errorf("%s with nobody signed in: err = %v; want a refusal (not signed in / no project open / administrator privileges required)", m.Name, err)
				}
				if app.requireUser() != nil || app.requireDB() != nil {
					t.Fatalf("%s with nobody signed in left a session or a project open", m.Name)
				}
			}
		})
	}
}

// callForError calls m and returns its final error result. A method that
// returns no error, or panics, fails the test: an unguarded method may do
// either.
func callForError(t *testing.T, m reflect.Method, args []reflect.Value) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s with nobody signed in panicked: %v", m.Name, r)
			err = nil
		}
	}()
	out := m.Func.Call(args)
	if len(out) == 0 || out[len(out)-1].Type() != reflect.TypeFor[error]() {
		t.Errorf("%s returns no error, so it cannot refuse; classify it in sessionFree or make it refuse", m.Name)
		return nil
	}
	if e := out[len(out)-1]; !e.IsNil() {
		return e.Interface().(error)
	}
	return nil
}

// The sign-in methods in sessionFree check credentials themselves. Given
// well-formed but wrong ones, each refuses and leaves nobody signed in and
// no account added.
func TestSignInMethodsRefuseWrongCredentials(t *testing.T) {
	const newPassword = "a-new-password-1234"
	calls := map[string]func(app *App) error{
		"Login": func(app *App) error {
			_, err := app.Login("alice", "not-alices-password")
			return err
		},
		"CreateAccount": func(app *App) error {
			_, err := app.CreateAccount("mallory", "Mallory", escrowTestPassword, false)
			return err
		},
		"CompleteFirstSignIn": func(app *App) error {
			_, err := app.CompleteFirstSignIn("alice", "not-alices-password", newPassword)
			return err
		},
		"ResetWithRecoveryCode": func(app *App) error {
			return app.ResetWithRecoveryCode("alice", "AAAA-BBBB-CCCC", newPassword)
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			app := signedOutStates["never signed in"](t)
			if err := call(app); err == nil {
				t.Fatalf("%s with wrong credentials and nobody signed in: succeeded, want refused", name)
			}
			if app.requireUser() != nil {
				t.Fatalf("%s with wrong credentials signed someone in", name)
			}
			accounts, err := app.store.List()
			if err != nil {
				t.Fatalf("store.List: %v", err)
			}
			if len(accounts) != 1 || accounts[0].Username != "alice" {
				t.Fatalf("accounts after %s = %v; want only alice", name, usernames(accounts))
			}
			// Alice's password still works.
			if _, err := app.Login("alice", escrowTestPassword); err != nil {
				t.Fatalf("Login(alice) after %s: %v", name, err)
			}
		})
	}
}

func usernames(accounts []users.Account) []string {
	names := make([]string, len(accounts))
	for i := range accounts {
		names[i] = accounts[i].Username
	}
	return names
}
