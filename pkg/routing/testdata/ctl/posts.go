package ctl

import "net/http"

type PostController struct{}

//go:route POST /users/:userID/posts
//go:route PUT /users/:userID/posts
func (PostController) Upsert(w http.ResponseWriter, r *http.Request) {}
