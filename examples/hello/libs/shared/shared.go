// Package shared is code the api, web and mobile apps all use.
package shared

// Name returns the library name.
func Name() string { return "shared" }

// Tagline is the line every app shows under its title: the web pages and the
// mobile app (which renders the same pages) get it from the web app's page data.
func Tagline() string { return "One Go codebase: server, browser and phone." }
