// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// gitRepo reads a clone made by actions/checkout with fetch-depth 0, where
// branches are remote refs under origin/.
type gitRepo struct{}

func gitOut(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output() // #nosec G204 -- fixed argv, no shell.
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func git(args ...string) ([]string, error) {
	out, err := gitOut(args...)
	return strings.Fields(out), err
}

func gitLines(args ...string) ([]string, error) {
	out, err := gitOut(args...)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

func ref(name string) string {
	if strings.HasPrefix(name, "v") {
		return "refs/tags/" + name + "^{commit}"
	}
	return "refs/remotes/origin/" + name
}

func (gitRepo) Tags() ([]string, error) { return git("tag", "--list", "v*") }

func (gitRepo) Branches() ([]string, error) {
	refs, err := git("for-each-ref", "--format=%(refname:lstrip=3)", "refs/remotes/origin/release/")
	return refs, err
}

func (gitRepo) Rev(name string) (string, error) {
	out, err := git("rev-parse", "--verify", ref(name))
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %w", name, err)
	}
	if len(out) != 1 {
		return "", fmt.Errorf("cannot resolve %s", name)
	}
	return out[0], nil
}

func (gitRepo) Subjects(from, to string) ([]string, error) {
	span := ref(to)
	if from != "" {
		span = ref(from) + ".." + span
	}
	return gitLines("log", "--format=%s", span)
}

func main() {
	monday := flag.Bool("monday", false, "also plan the weekly minor release")
	channels := flag.Bool("channels", false, "print the beta and stable versions instead of a plan")
	flag.Parse()
	if *channels {
		tags, err := gitRepo{}.Tags()
		if err != nil {
			fmt.Fprintln(os.Stderr, "releaseplan:", err)
			os.Exit(1)
		}
		beta, stable := Channels(tags)
		fmt.Printf("BETA=%s\nSTABLE=%s\n", beta, stable)
		return
	}
	actions, err := Plan(gitRepo{}, *monday)
	if err != nil {
		fmt.Fprintln(os.Stderr, "releaseplan:", err)
		os.Exit(1)
	}
	for _, a := range actions {
		fmt.Println(a)
	}
}
