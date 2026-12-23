package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *api) signup(c *gin.Context) {
	var req credentialsRequest
	if !decodeJSON(c, &req) {
		return
	}
	s, err := a.auth.Signup(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, toSessionDTO(s))
}

func (a *api) login(c *gin.Context) {
	var req credentialsRequest
	if !decodeJSON(c, &req) {
		return
	}
	s, err := a.auth.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toSessionDTO(s))
}

func (a *api) me(c *gin.Context) {
	u, err := a.auth.Me(c.Request.Context(), c.GetString(userIDKey))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserDTO(*u))
}
