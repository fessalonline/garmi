package ctl

import "net/http"

type UserController struct{}

//go:route GET /users
func (c *UserController) List(w http.ResponseWriter, r *http.Request) {}

// Show returns one user.
//
//go:route GET /users/:id
func (c *UserController) Show(w http.ResponseWriter, r *http.Request) {}
