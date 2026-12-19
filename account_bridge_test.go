package main

import (
	"Cryon2/internal/core"
	"encoding/json"
	"reflect"
	"testing"
)

func TestAccountBindingsSupportWailsReturnContract(t *testing.T) {
	typ := reflect.TypeOf(&App{})
	for _, name := range []string{"CurrentAccount", "ContinueAsGuest", "LoginAccount", "RegisterAccount"} {
		method, ok := typ.MethodByName(name)
		if !ok || method.Type.NumOut() != 2 || method.Type.Out(1) != reflect.TypeOf((*error)(nil)).Elem() {
			t.Fatalf("%s must return exactly (value, error) for Wails", name)
		}
	}
	app := &App{App: &core.App{}}
	account, err := app.CurrentAccount()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(account)
	if err != nil || string(encoded) != "null" {
		t.Fatalf("missing session must be JSON null: %s, %v", encoded, err)
	}
}
