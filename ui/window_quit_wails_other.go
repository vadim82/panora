//go:build wails && !linux

package main

import "context"

func presentDesktopWindow(string) {}

func serveDesktopWindow(context.Context, string, bool, func(), func(string)) func() { return nil }
