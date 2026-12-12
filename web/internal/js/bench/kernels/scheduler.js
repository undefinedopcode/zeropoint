// An object-oriented task scheduler in the style of the Richards
// benchmark: classes, subclasses, virtual calls and a work queue of
// linked packets.
class Packet {
  constructor(link, kind) { this.link = link; this.kind = kind; this.count = 0; }
}
class Task {
  constructor(sched, id, prio) { this.sched = sched; this.id = id; this.prio = prio; this.queue = null; this.done = 0; }
  enqueue(p) { p.link = null; if (this.queue === null) { this.queue = p; return; } let q = this.queue; while (q.link !== null) q = q.link; q.link = p; }
  take() { const p = this.queue; if (p !== null) this.queue = p.link; return p; }
  step() { return null; }
}
class Worker extends Task {
  step() { const p = this.take(); if (p === null) return null; p.count++; this.done++; return p; }
}
class Device extends Task {
  step() { const p = this.take(); if (p === null) return null; p.count += 2; this.done++; return p; }
}
class Handler extends Task {
  step() {
    const p = this.take(); if (p === null) return null;
    this.done++;
    return p;
  }
}
class Scheduler {
  constructor() { this.tasks = []; this.moves = 0; }
  add(t) { this.tasks.push(t); return t; }
  run(steps) {
    const tasks = this.tasks;
    for (let s = 0; s < steps; s++) {
      for (let i = 0; i < tasks.length; i++) {
        const p = tasks[i].step();
        if (p !== null) { tasks[(i + p.kind + 1) % tasks.length].enqueue(p); this.moves++; }
      }
    }
  }
}
function run(n) {
  const s = new Scheduler();
  for (let i = 0; i < 4; i++) { s.add(new Worker(s, i, 1)); s.add(new Device(s, i + 4, 2)); s.add(new Handler(s, i + 8, 3)); }
  for (let i = 0; i < 24; i++) s.tasks[i % s.tasks.length].enqueue(new Packet(null, i % 3));
  s.run(n);
  let done = 0;
  for (const t of s.tasks) done += t.done;
  return s.moves + done;
}
