package web

import (
	"time"
)

// A page that isn't seen (a tab behind another) does less, as in
// browsers: it's told so (document.hidden, visibilitychange), its
// animation frames stop, its timers run once a second (once a minute
// after a while), its videos' pictures aren't decoded, and it's laid out
// only as what waits for that needs.

const (
	hiddenTimers = time.Second      // how often a hidden page's timers run
	hiddenLong   = 5 * time.Minute  // hidden for this long, those that set each other
	longTimers   = time.Minute      // run this often
	longNest     = 5                // (from this many deep)
	soundTail    = 30 * time.Second // a page that was heard has its timers for this long
	// hiddenFrame is how long after a hidden page's last frame another
	// may be laid out (what came of images, mostly).
	hiddenFrame = 250 * time.Millisecond
)

// SetVisible tells the page whether it's seen: false, for a tab that
// isn't the one in front. (From any goroutine, as often as it suits; a
// page is seen until told otherwise.)
func (z *Zero) SetVisible(on bool) {
	if z.unseenSet.Swap(!on) != !on {
		z.post(func() { z.setUnseen(!on) })
	}
}

// setUnseen is SetVisible on the page's goroutine.
func (z *Zero) setUnseen(un bool) {
	if z.unseen == un {
		return
	}
	z.unseen, z.unseenAt = un, time.Now()
	if un {
		z.activeSync() // (before it's told it's hidden)
	} else {
		defer z.activeSync()
	}
	if th := z.th; th != nil {
		th.mu.Lock()
		th.hidden = un
		if !un { // (show what's become of it)
			th.dirty, th.painted = true, th.painted || !th.ticking
		}
		th.mu.Unlock()
		th.kick(false)
	}
	var envs []*scriptEnv
	z.eachEnv(func(e *scriptEnv) { envs = append(envs, e) })
	for _, e := range envs {
		for _, p := range e.media {
			p.setUnseen(un)
		}
		if !un {
			e.wakeTimers()
		}
	}
	for _, e := range envs {
		if !e.left && !e.closed {
			e.fire(e.d.dom.Root, newEvent("visibilitychange", true, false))
		}
	}
	if !un && z.th == nil {
		z.restyled()
	}
}

// eachEnv calls f with the page's scripts, and its frames'.
func (z *Zero) eachEnv(f func(*scriptEnv)) {
	if z.js != nil {
		f(z.js)
	}
	for _, fr := range z.childFrames() {
		fr.child.eachEnv(f)
	}
}

// isHidden is document.hidden.
func (e *scriptEnv) isHidden() bool { return e.left || e.z.top().unseen }

// heard says the page makes a sound, or has a call on: its timers aren't
// held back.
func (e *scriptEnv) heard() bool {
	if len(e.rtc.pcs) > 0 || len(e.audio.ctxs) > 0 {
		return true
	}
	for _, p := range e.media {
		if p.heard() {
			return true
		}
	}
	return false
}

// timerWait is how long t, due at t.due, waits: longer than till then on
// a page that isn't seen.
func (e *scriptEnv) timerWait(t *jsTimer, now time.Time) (d time.Duration, held bool) {
	d = max(t.due.Sub(now), 0)
	z := e.z.top()
	if !z.unseen || e.loading() {
		return d, false
	}
	loud := false
	z.eachEnv(func(e *scriptEnv) { loud = loud || e.heard() })
	if loud {
		z.heardAt = now
	}
	if now.Sub(z.heardAt) < soundTail {
		return d, false
	}
	every := hiddenTimers
	if t.nest >= longNest && now.Sub(z.unseenAt) > hiddenLong {
		every = longTimers
	}
	// (all at once, so that the page wakes once for them)
	since := t.due.Sub(z.unseenAt)
	at := z.unseenAt.Add((since + every - 1) / every * every)
	return max(at.Sub(now), 0), true
}

// wakeTimers has the timers held back while the page wasn't seen run
// when they're due.
func (e *scriptEnv) wakeTimers() {
	now := time.Now()
	for _, t := range e.timers {
		if t.held && !t.gone && t.t != nil && t.t.Stop() {
			e.waitTimer(t, now)
		}
	}
}

// setUnseen has a video's pictures left alone while they aren't seen.
func (p *mediaPlayer) setUnseen(un bool) {
	p.mu.Lock()
	p.unseen = un
	p.cond.Broadcast()
	p.mu.Unlock()
}

// askedFor is how long a video that's far from what shows has its
// pictures decoded once one's been asked for, and catchUp how long a
// script that draws it waits for the first.
const (
	askedFor = time.Second
	catchUp  = 300 * time.Millisecond
)

// rests says whether the pictures are left alone: nobody sees them. (p.mu
// held.)
func (p *mediaPlayer) rests() bool {
	return !p.pip && (p.unseen || p.far && time.Since(p.asked) > askedFor)
}

// setFar notes whether the video's far from what shows.
func (p *mediaPlayer) setFar(far bool) {
	p.mu.Lock()
	if p.far != far {
		p.far = far
		p.cond.Broadcast()
	}
	p.mu.Unlock()
}

// ask notes that a picture's asked for.
func (p *mediaPlayer) ask() {
	p.mu.Lock()
	was := p.rests()
	p.asked = time.Now()
	if was {
		p.cond.Broadcast()
	}
	p.mu.Unlock()
}

// isBehind says whether the pictures are of before they were left alone,
// and are being caught up with.
func (p *mediaPlayer) isBehind() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.frames)
	return p.behind && (!p.unseen || p.pip) && !p.closed && !p.videoOff && !p.vEOS && n > 0 && p.now > p.frames[n-1].t
}

// farVideos has the videos that are far from what shows left alone, and
// those that have come near (as near as lazy images are fetched) not.
func (e *scriptEnv) farVideos() {
	if e.z.page == nil || e.closed {
		return
	}
	m := [4]ioMargin{{v: lazyNear}, {v: lazyNear}, {v: lazyNear}, {v: lazyNear}}
	for n, u := range e.mediaUIs {
		if p := e.media[u.id]; p != nil && p.video {
			p.setFar(!n.Connected() || !e.seen(n, nil, [4]ioMargin{}, m).in)
		}
	}
}

// heard says it's playing with sound.
func (p *mediaPlayer) heard() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing && p.vol > 0 && !p.audioOff
}
