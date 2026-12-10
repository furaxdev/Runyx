package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/furaxdev/runyx/internal/automation"
	"github.com/furaxdev/runyx/internal/bench"
	"github.com/furaxdev/runyx/internal/routines"
	"github.com/google/uuid"
)

// RoutinesExtras wires item 13's scheduled automation to the HTTP API
// for the first time (see internal/routines's package doc for exactly
// what a Routine is and isn't — a saved prompt run on a schedule
// against a model, nothing more). Creating/enabling/disabling/deleting
// a routine here also (un)schedules it on Scheduler directly, so the
// daemon's in-memory schedule never drifts from what's persisted in
// Store.
type RoutinesExtras struct {
	Store     *routines.Store
	Scheduler *automation.Scheduler
	Server    *Server // for ensureInstance + bench.Run, same as M6Extras' bench/arena

	running sync.Map // routine ID -> struct{}, while a run is in progress
}

// RegisterRoutines wires the routes onto mux.
func (e *RoutinesExtras) RegisterRoutines(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/runyx/routines", e.handleList)
	mux.HandleFunc("POST /api/runyx/routines", e.handleCreate)
	mux.HandleFunc("POST /api/runyx/routines/{id}/toggle", e.handleToggle)
	mux.HandleFunc("DELETE /api/runyx/routines/{id}", e.handleDelete)
	mux.HandleFunc("POST /api/runyx/routines/{id}/run-now", e.handleRunNow)
	mux.HandleFunc("GET /api/runyx/routines/{id}/runs", e.handleListRuns)
}

// Schedule adds r to the Scheduler, with Run wired to actually execute
// it and record the result. Exported so the daemon can call it at
// startup to restore every enabled routine's schedule (routines persist
// across restarts; Scheduler itself is in-memory only).
func (e *RoutinesExtras) Schedule(r routines.Routine) error {
	if err := routines.ValidateCron(r.CronExpr); err != nil {
		return err
	}
	return e.Scheduler.Add(automation.Task{
		ID:       r.ID,
		Name:     r.Name,
		CronExpr: r.CronExpr,
		Run:      func() { e.run(r) },
	})
}

// run actually executes a routine: the exact same chat-completion call
// a normal chat message makes (bench.Run, reused as-is — it already
// does "stream a completion against a running instance and collect the
// full text"), never a tool-using agent loop. Errors (model fetch
// failure, the model erroring) are recorded as a failed Run, not
// returned anywhere a caller would see synchronously, since this also
// runs from the cron scheduler's own goroutine with no caller to
// return to. A run is skipped while the previous one is still going.
func (e *RoutinesExtras) run(r routines.Routine) {
	if !e.tryStart(r.ID) {
		return
	}
	defer e.running.Delete(r.ID)
	e.execute(r)
}

func (e *RoutinesExtras) tryStart(id string) bool {
	_, busy := e.running.LoadOrStore(id, struct{}{})
	return !busy
}

func (e *RoutinesExtras) execute(r routines.Routine) {
	run := routines.Run{ID: uuid.NewString(), RoutineID: r.ID, StartedAt: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	inst, _, err := e.Server.ensureInstance(ctx, r.Model)
	if err != nil {
		run.Error = err.Error()
	} else if result, err := bench.Run(ctx, e.Server.Client, inst.BaseURL, r.Model, r.Prompt); err != nil {
		run.Error = err.Error()
	} else {
		run.Output = result.Text
	}
	run.FinishedAt = time.Now().UTC()
	_ = e.Store.RecordRun(run)
}

func (e *RoutinesExtras) handleList(w http.ResponseWriter, r *http.Request) {
	list, err := e.Store.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (e *RoutinesExtras) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, CronExpr, Prompt, Model string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Prompt) == "" || strings.TrimSpace(req.Model) == "" {
		writeError(w, http.StatusBadRequest, jsonErr("Name, Prompt, and Model are all required"))
		return
	}
	if err := routines.ValidateCron(req.CronExpr); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	created, err := e.Store.Create(req.Name, req.CronExpr, req.Prompt, req.Model)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := e.Schedule(created); err != nil {
		// A bad cron expression surfaces only here (robfig/cron parses
		// it) -- roll back the just-created row rather than leaving an
		// unscheduled routine the user never actually gets to run.
		_ = e.Store.Delete(created.ID)
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (e *RoutinesExtras) handleToggle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct{ Enabled bool }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Enabled {
		rt, err := e.Store.Get(id)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		if err := e.Schedule(rt); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	} else {
		e.Scheduler.Remove(id)
	}
	if err := e.Store.SetEnabled(id, req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (e *RoutinesExtras) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	e.Scheduler.Remove(id)
	if err := e.Store.Delete(id); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *RoutinesExtras) handleRunNow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rt, err := e.Store.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	// Asynchronous: a routine's prompt is a real model completion,
	// which can take well over any reasonable HTTP response time. The
	// caller polls GET .../runs afterward to see the result, same
	// shape as a scheduled run.
	if !e.tryStart(rt.ID) {
		writeError(w, http.StatusConflict, jsonErr("this routine is already running"))
		return
	}
	go func() {
		defer e.running.Delete(rt.ID)
		e.execute(rt)
	}()
	w.WriteHeader(http.StatusAccepted)
}

func (e *RoutinesExtras) handleListRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runs, err := e.Store.ListRuns(id, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, runs)
}
