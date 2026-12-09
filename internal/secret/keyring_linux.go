//go:build linux

package secret

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The desktop keyring, over the freedesktop Secret Service API on the session bus (GNOME
// Keyring, oo7, KWallet all serve it). It holds one item for the app: the sealing key, as
// base64 text, in the default collection (the login keyring).

// sealAttrs find the sealing key's item; sealLabel names it in the keyring's own app (GNOME's
// Passwords and Keys, KWallet Manager). Never change the attributes, or the key is not found
// and every stored key is lost.
var sealAttrs = map[string]string{"application": "ipg", "purpose": "api-key-seal"}

const sealLabel = "ipg: encrypts saved API keys"

// callTimeout bounds every keyring call but a prompt: a keyring that does not answer must not
// hold up the app's start for long.
const callTimeout = 5 * time.Second

// promptTimeout is how long the user has to answer the keyring's unlock prompt. The app's start
// waits for it (the key is opened to build the client), so it is bounded.
const promptTimeout = 60 * time.Second

const (
	ssName       = "org.freedesktop.secrets"
	ssPath       = dbus.ObjectPath("/org/freedesktop/secrets")
	ssService    = "org.freedesktop.Secret.Service"
	ssCollection = "org.freedesktop.Secret.Collection"
	ssItem       = "org.freedesktop.Secret.Item"
	ssSession    = "org.freedesktop.Secret.Session"
	ssPrompt     = "org.freedesktop.Secret.Prompt"
	// noPath is the API's "none": no prompt needed, no such alias.
	noPath = dbus.ObjectPath("/")
)

// ssSecret is the API's Secret struct, (oayays).
type ssSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// secretService is the keyStore of the desktop keyring.
type secretService struct {
	attrs map[string]string
	label string
}

// load connects for the one call and leaves: the key is kept in memory afterwards (master), so
// the keyring is asked once per run.
func (s secretService) load(create bool) ([]byte, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, keyringError{ReasonNoKeyring, err}
	}
	defer conn.Close()
	k := ssConn{conn}
	session, err := k.openSession()
	if err != nil {
		return nil, err
	}
	defer k.call(session, ssSession+".Close")
	items, err := k.find(s.attrs)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 {
		return k.readKey(items[0], session)
	}
	if !create {
		return nil, nil
	}
	return k.makeKey(session, s.label, s.attrs)
}

// ssConn makes Secret Service calls on one connection.
type ssConn struct{ conn *dbus.Conn }

// call makes one method call, bounded by callTimeout.
func (k ssConn) call(path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return k.conn.Object(ssName, path).CallWithContext(ctx, method, 0, args...)
}

// callErr says why a call failed: no keyring on the bus, no answer in time, or anything else.
func callErr(err error) error {
	var de dbus.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return keyringError{ReasonTimeout, err}
	case errors.As(err, &de) && (de.Name == "org.freedesktop.DBus.Error.ServiceUnknown" ||
		de.Name == "org.freedesktop.DBus.Error.NameHasNoOwner"):
		return keyringError{ReasonNoKeyring, err}
	}
	return keyringError{ReasonFailed, err}
}

// openSession opens a "plain" session: the key crosses the session bus unencrypted, which only
// this user's processes can reach (as libsecret does by default on a local bus).
func (k ssConn) openSession() (dbus.ObjectPath, error) {
	var out dbus.Variant
	var session dbus.ObjectPath
	if err := k.call(ssPath, ssService+".OpenSession", "plain", dbus.MakeVariant("")).Store(&out, &session); err != nil {
		return "", callErr(err)
	}
	return session, nil
}

// find returns the items holding the key, unlocking them first when they are locked.
func (k ssConn) find(attrs map[string]string) ([]dbus.ObjectPath, error) {
	var unlocked, locked []dbus.ObjectPath
	if err := k.call(ssPath, ssService+".SearchItems", attrs).Store(&unlocked, &locked); err != nil {
		return nil, callErr(err)
	}
	if len(unlocked) > 0 || len(locked) == 0 {
		return unlocked, nil
	}
	if err := k.unlock(locked); err != nil {
		return nil, err
	}
	return locked, nil
}

// unlock unlocks collections or items, through the keyring's prompt when it asks for one.
func (k ssConn) unlock(objects []dbus.ObjectPath) error {
	var done []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := k.call(ssPath, ssService+".Unlock", objects).Store(&done, &prompt); err != nil {
		return callErr(err)
	}
	return k.prompt(prompt)
}

// prompt shows a prompt the keyring asked for (its unlock dialog) and waits for the answer, at
// most promptTimeout. noPath needs none.
func (k ssConn) prompt(p dbus.ObjectPath) error {
	if p == noPath || p == "" {
		return nil
	}
	match := []dbus.MatchOption{dbus.WithMatchObjectPath(p), dbus.WithMatchInterface(ssPrompt), dbus.WithMatchMember("Completed")}
	if err := k.conn.AddMatchSignal(match...); err != nil {
		return callErr(err)
	}
	defer k.conn.RemoveMatchSignal(match...)
	ch := make(chan *dbus.Signal, 4)
	k.conn.Signal(ch)
	defer k.conn.RemoveSignal(ch)
	if err := k.call(p, ssPrompt+".Prompt", "").Err; err != nil {
		return callErr(err)
	}
	timer := time.NewTimer(promptTimeout)
	defer timer.Stop()
	for {
		select {
		case sig := <-ch:
			if sig == nil || sig.Path != p || sig.Name != ssPrompt+".Completed" {
				continue
			}
			if len(sig.Body) > 0 {
				if dismissed, _ := sig.Body[0].(bool); dismissed {
					return keyringError{ReasonDismissed, errors.New("unlock prompt dismissed")}
				}
			}
			return nil
		case <-timer.C:
			k.call(p, ssPrompt+".Dismiss")
			return keyringError{ReasonTimeout, errors.New("unlock prompt not answered")}
		}
	}
}

// readKey reads the sealing key from its item. A value that is not a key of the right size was
// damaged outside the app: it is left alone and nothing seals this run.
func (k ssConn) readKey(item, session dbus.ObjectPath) ([]byte, error) {
	var sec ssSecret
	if err := k.call(item, ssItem+".GetSecret", session).Store(&sec); err != nil {
		return nil, callErr(err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sec.Value)))
	if err != nil || len(key) != keySize {
		return nil, keyringError{ReasonFailed, errors.New("the keyring's sealing key is damaged")}
	}
	return key, nil
}

// makeKey makes a new sealing key and stores it in the default collection.
func (k ssConn) makeKey(session dbus.ObjectPath, label string, attrs map[string]string) ([]byte, error) {
	coll, err := k.collection()
	if err != nil {
		return nil, err
	}
	if err := k.unlock([]dbus.ObjectPath{coll}); err != nil {
		return nil, err
	}
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, keyringError{ReasonFailed, err}
	}
	props := map[string]dbus.Variant{
		ssItem + ".Label":      dbus.MakeVariant(label),
		ssItem + ".Attributes": dbus.MakeVariant(attrs),
	}
	sec := ssSecret{Session: session, Parameters: []byte{}, Value: []byte(base64.StdEncoding.EncodeToString(key)), ContentType: "text/plain"}
	var item, prompt dbus.ObjectPath
	if err := k.call(coll, ssCollection+".CreateItem", props, sec, false).Store(&item, &prompt); err != nil {
		return nil, callErr(err)
	}
	if err := k.prompt(prompt); err != nil {
		return nil, err
	}
	return key, nil
}

// collection is where a new key goes: the default collection, else one called login. Never
// the session collection, which is forgotten at logout and would take every stored key with it.
func (k ssConn) collection() (dbus.ObjectPath, error) {
	var coll dbus.ObjectPath
	if err := k.call(ssPath, ssService+".ReadAlias", "default").Store(&coll); err != nil {
		return "", callErr(err)
	}
	if coll == noPath || coll == "" {
		var v dbus.Variant
		if err := k.call(ssPath, "org.freedesktop.DBus.Properties.Get", ssService, "Collections").Store(&v); err != nil {
			return "", callErr(err)
		}
		all, _ := v.Value().([]dbus.ObjectPath)
		for _, c := range all {
			if strings.HasSuffix(string(c), "/login") {
				coll = c
			}
		}
	}
	if coll == noPath || coll == "" || strings.HasSuffix(string(coll), "/session") {
		return "", keyringError{ReasonNoKeyring, errors.New("no lasting collection")}
	}
	return coll, nil
}
