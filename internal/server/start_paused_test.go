package server

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func TestPausedStartupAndExplicitResume(t *testing.T) {
	skipWithoutDSN(t)
	dir := t.TempDir()
	before, err := NewManager(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	defer restoreConcurrencySetting(t, before)()
	if err := before.SetConcurrency(false, defaultConcurrencyLimit); err != nil {
		t.Fatal(err)
	}

	tasks := map[string]*Task{}
	for _, state := range []string{"running", "queued", "paused", "done"} {
		task, err := before.CreateTask("restart "+state, "dummy", nil, 3600, 0)
		if err != nil {
			t.Fatal(err)
		}
		tasks[state] = task
		id, _ := strconv.ParseInt(task.ID, 10, 64)
		defer func() { _ = before.pg.DeleteTask(id) }()
	}
	if _, err := before.StampTaskFirstRun(tasks["running"].ID); err != nil {
		t.Fatal(err)
	}
	if err := before.EnqueueTask(tasks["queued"].ID, "bootstrap"); err != nil {
		t.Fatal(err)
	}
	if err := before.ApplyTaskPause(tasks["paused"].ID); err != nil {
		t.Fatal(err)
	}
	doneID, _ := strconv.ParseInt(tasks["done"].ID, 10, 64)
	if err := before.pg.SetStatus(doneID, "done"); err != nil {
		t.Fatal(err)
	}

	after, err := NewManager(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	s := newAdmissionTestServer(after, nil)
	s.startPaused = true
	if err := s.restoreTaskRuntimes(); err != nil {
		t.Fatal(err)
	}
	for state, original := range tasks {
		task, ok := after.Task(original.ID)
		if !ok {
			t.Fatalf("%s task not restored", state)
		}
		id, _ := strconv.ParseInt(task.ID, 10, 64)
		stored, err := after.pg.GetTask(id)
		if err != nil || stored == nil {
			t.Fatalf("read %s task: %v", state, err)
		}
		if state == "done" {
			if stored.Status != "done" || stored.Paused || s.engine.IsPaused(task.ID) {
				t.Fatalf("terminal task changed: %+v", stored)
			}
			continue
		}
		if !stored.Paused || stored.Queued || !s.engine.IsPaused(task.ID) || s.engine.Started(task.ID) {
			t.Fatalf("%s task was not parked: %+v", state, stored)
		}
		if _, started := s.engine.coordStarted.Load(task.ID); started {
			t.Fatalf("%s task started a deadline coordinator", state)
		}
	}

	running, _ := after.Task(tasks["running"].ID)
	if _, err := s.applyTaskControl(running, "resume"); err != nil {
		t.Fatal(err)
	}
	defer s.engine.StopTask(running.ID)
	if running.lifecycleSnapshot().Paused || s.engine.IsPaused(running.ID) || !s.engine.Started(running.ID) {
		t.Fatal("explicit resume did not start the parked task")
	}
	if _, started := s.engine.coordStarted.Load(running.ID); !started {
		t.Fatal("explicit resume did not restore the deadline coordinator")
	}
}

func TestPausedStartupFailsWhenPauseCannotPersist(t *testing.T) {
	skipWithoutDSN(t)
	dir := t.TempDir()
	before, err := NewManager(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	task, err := before.CreateTask("pause failure", "dummy", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(task.ID, 10, 64)
	defer func() { _ = before.pg.DeleteTask(id) }()
	query := fmt.Sprintf(`CREATE FUNCTION fail_startup_pause_fixture() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN IF NEW.id = %d AND NEW.paused THEN RAISE EXCEPTION 'fixture pause failure'; END IF; RETURN NEW; END $$`, id)
	if _, err := before.pg.Exec(query); err != nil {
		t.Fatal(err)
	}
	defer before.pg.Exec(`DROP FUNCTION fail_startup_pause_fixture() CASCADE`)
	if _, err := before.pg.Exec(`CREATE TRIGGER fail_startup_pause_fixture BEFORE UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION fail_startup_pause_fixture()`); err != nil {
		t.Fatal(err)
	}
	after, err := NewManager(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	s := newAdmissionTestServer(after, nil)
	s.startPaused = true
	if err := s.restoreTaskRuntimes(); err == nil || !strings.Contains(err.Error(), "fixture pause failure") {
		t.Fatalf("pause persistence failure was not propagated: %v", err)
	}
	if !s.engine.IsPaused(task.ID) || s.engine.Started(task.ID) {
		t.Fatal("task was not held behind the execution barrier")
	}
}
