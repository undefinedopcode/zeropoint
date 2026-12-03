package dom

import "testing"

func FuzzParse(f *testing.F) {
	for _, s := range []string{"<p>a", "<table><td>x", "<div><div><div>", "<svg><foreignObject><p>", "<!doctype html>",
		"<template><b>", "<select><option>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseString(s)
		if err != nil {
			return
		}
		n := 0
		d.Root.Walk(func(*Node) bool { n++; return true })
	})
}
