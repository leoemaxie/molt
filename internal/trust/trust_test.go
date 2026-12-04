/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package trust

import (
	"errors"
	"testing"
)

func TestSignVerify(t *testing.T) {
	pub, priv, err := Generate("test")
	if err != nil {
		t.Fatal(err)
	}

	k, err := ParseKey(pub)
	if err != nil || k.Name != "test" {
		t.Fatalf("%v %v", k, err)
	}

	data := []byte(`{"plugins":[]}`)

	sig, err := Sign(priv, data)
	if err != nil {
		t.Fatal(err)
	}

	got, err := Verify([]Key{k}, data, sig)
	if err != nil || got.ID != k.ID {
		t.Fatalf("%v %v", got, err)
	}

	if _, err := Verify([]Key{k}, append(data, ' '), sig); err == nil {
		t.Fatal("tampered data must fail")
	}

	if _, err := Verify(nil, data, sig); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("want ErrUntrusted, got %v", err)
	}

	if _, err := Verify([]Key{k}, data, "garbage"); err == nil {
		t.Fatal("malformed signature must fail")
	}
}

func TestParseKeys(t *testing.T) {
	pub, _, _ := Generate("a b")

	keys, err := ParseKeys([]byte("# c\n\n" + pub + "\n"))
	if err != nil || len(keys) != 1 || keys[0].Name != "a b" {
		t.Fatalf("%v %v", keys, err)
	}

	if _, err := ParseKeys([]byte("nope")); err == nil {
		t.Fatal("want error")
	}

	_ = Official()
}
