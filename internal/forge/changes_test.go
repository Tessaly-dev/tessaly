// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func TestOpenChanges(t *testing.T) {
	bin, dir := fakeGH(t, `echo '[
{"number":7,"title":"Fix login","url":"https://github.com/acme/app/pull/7","state":"OPEN","headRefName":"fix-login","headRefOid":"`+sha+`","isCrossRepository":false},
{"number":8,"title":"From a fork","url":"https://github.com/acme/app/pull/8","state":"OPEN","headRefName":"main","headRefOid":"`+sha+`","isCrossRepository":true},
{"number":9,"title":"Bad branch","url":"https://github.com/acme/app/pull/9","state":"OPEN","headRefName":"--upload-pack=x","headRefOid":"`+sha+`"},
{"number":10,"title":"Bad URL","url":"javascript:alert(1)","state":"OPEN","headRefName":"ok","headRefOid":"`+sha+`"},
{"number":11,"title":"Bad sha","url":"https://github.com/acme/app/pull/11","state":"OPEN","headRefName":"ok","headRefOid":"HEAD~1"}
]'`)
	list, err := GitHub{Bin: bin}.OpenChanges(context.Background(), t.TempDir(), "--web login")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].HeadBranch != "fix-login" || list[0].Fork || !list[1].Fork {
		t.Errorf("list = %+v, want #7 and the fork #8 only", list)
	}
	args := read(t, filepath.Join(dir, "args"))
	if !strings.Contains(args, "pr\nlist\n--state=open\n") || !strings.HasSuffix(args, "\n--search=--web login\n") {
		t.Errorf("args = %q", args)
	}
}

func TestChange(t *testing.T) {
	bin, dir := fakeGH(t, `echo '{"number":7,"title":"Fix login","url":"https://github.com/acme/app/pull/7","state":"OPEN","headRefName":"fix/login","headRefOid":"`+sha+`"}'`)
	c, err := GitHub{Bin: bin}.Change(context.Background(), t.TempDir(), 7)
	if err != nil || c.HeadSHA != sha || c.HeadBranch != "fix/login" || c.URL != "https://github.com/acme/app/pull/7" {
		t.Fatalf("Change = %+v, %v", c, err)
	}
	if args := read(t, filepath.Join(dir, "args")); !strings.HasSuffix(args, "\n--\n7\n") {
		t.Errorf("args = %q", args)
	}
	if _, err := (GitHub{Bin: bin}).Change(context.Background(), t.TempDir(), 0); !errors.Is(err, ErrBadChange) {
		t.Errorf("Change(0) err = %v", err)
	}
}

func TestChangeRefusesClosed(t *testing.T) {
	bin, _ := fakeGH(t, `echo '{"number":7,"title":"x","url":"https://github.com/acme/app/pull/7","state":"MERGED","headRefName":"x","headRefOid":"`+sha+`"}'`)
	if _, err := (GitHub{Bin: bin}).Change(context.Background(), t.TempDir(), 7); !errors.Is(err, ErrBadChange) {
		t.Errorf("err = %v, want ErrBadChange", err)
	}
}

func TestValidBranch(t *testing.T) {
	for name, want := range map[string]bool{
		"main": true, "fix/login": true, "": false, "-x": false, "a..b": false, "a b": false, "a~1": false, "a:b": false,
	} {
		if got := validBranch(name); got != want {
			t.Errorf("validBranch(%q) = %v, want %v", name, got, want)
		}
	}
}
