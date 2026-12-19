package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func (s *Server) requireBotMgr(w http.ResponseWriter) bool {
	if s.botMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "BOTS_NOT_CONFIGURED", "Bot manager is not configured.")
		return false
	}
	return true
}

func (s *Server) handleListBots(w http.ResponseWriter, _ *http.Request) {
	if !s.requireBotMgr(w) {
		return
	}
	bots, err := s.botMgr.ListBots()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "LIST_BOTS_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": bots})
}

func (s *Server) handleAddBot(w http.ResponseWriter, r *http.Request) {
	if !s.requireBotMgr(w) {
		return
	}
	var body struct {
		Label string `json:"label"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid add bot payload.")
		return
	}
	info, err := s.botMgr.AddBot(r.Context(), body.Label, body.Token)
	if err != nil {
		writeError(w, http.StatusBadRequest, "ADD_BOT_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"bot": info})
}

func (s *Server) handleDeleteBot(w http.ResponseWriter, r *http.Request) {
	if !s.requireBotMgr(w) {
		return
	}
	id := r.PathValue("id")
	if err := s.botMgr.RemoveBot(r.Context(), id); err != nil {
		if errors.Is(err, tg.ErrWorkerNotFound) {
			writeError(w, http.StatusNotFound, "BOT_NOT_FOUND", "Bot not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "REMOVE_BOT_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleTestBot(w http.ResponseWriter, r *http.Request) {
	if !s.requireBotMgr(w) {
		return
	}
	id := r.PathValue("id")
	info, err := s.botMgr.TestBot(r.Context(), id)
	if err != nil {
		if errors.Is(err, tg.ErrWorkerNotFound) {
			writeError(w, http.StatusNotFound, "BOT_NOT_FOUND", "Bot not found.")
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"bot": info, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bot": info})
}
