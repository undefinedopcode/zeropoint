package web

// orderedRun is a script inserted with async set false, in the
// document's list of those that run in the order they were put in: run
// once it's fetched and those before it have run.
type orderedRun struct {
	ready bool
	run   func()
}

// whenTurn runs a fetched inserted script's run now, or (turn: one of
// the ordered) once those put in before it have run.
func (e *scriptEnv) whenTurn(turn *orderedRun, run func()) {
	if turn == nil {
		run()
		return
	}
	turn.run, turn.ready = run, true
	for len(e.inOrder) > 0 && e.inOrder[0].ready {
		r := e.inOrder[0]
		e.inOrder = e.inOrder[1:]
		r.run()
	}
}
