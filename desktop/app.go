package main

import "context"

// App is the home for every binding the frontend calls.
type App struct {
	ctx context.Context
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

// Version is shown on the placeholder page.
func (a *App) Version() string { return "3.0.0-dev" }
