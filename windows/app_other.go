//go:build !windows

package main

func showProblem(string) {}

func runApp() { fail("The app needs Windows. Elsewhere only the checks run, with DESKBUOY_FAKE=1.") }
