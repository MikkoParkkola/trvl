package main

import (
	"regexp"
	"testing"

	"github.com/spf13/cobra"
)

// A new user does not know the author: help says what a command does.
func TestHelpNamesNobody(t *testing.T) {
	author := regexp.MustCompile(`(?i)\bmikko\b`)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if m := author.FindString(c.Short + c.Long + c.Example + c.LocalFlags().FlagUsages()); m != "" {
			t.Errorf("the help of %q names %s", c.CommandPath(), m)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd)
}
