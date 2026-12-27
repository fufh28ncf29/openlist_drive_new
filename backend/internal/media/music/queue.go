package music

import (
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
)

type Entry struct {
	ID    string `json:"id"`
	Track string `json:"trackId"`
}
type Queue struct {
	Rev     string  `json:"rev"`
	Entries []Entry `json:"entries"`
	Current *string `json:"currentId"`
	Repeat  string  `json:"repeat"`
	Shuffle bool    `json:"shuffle"`
	Playing bool    `json:"playing"`
	Session *string `json:"sessionId"`
}
type State struct {
	Queue
	Seq      string
	Position int64
	Owners   map[string]string
}
type Action struct {
	Rev     string   `json:"rev"`
	Action  string   `json:"action"`
	Tracks  []string `json:"trackIds,omitempty"`
	Folder  string   `json:"folderId,omitempty"`
	Entry   string   `json:"entryId,omitempty"`
	Repeat  string   `json:"repeat,omitempty"`
	Shuffle *bool    `json:"shuffle,omitempty"`
}
type Event struct {
	Session  string `json:"sessionId"`
	Entry    string `json:"entryId"`
	Seq      string `json:"seq"`
	State    string `json:"state"`
	Position *int64 `json:"positionMs"`
}

func Empty() State {
	return State{Queue: Queue{Rev: "0", Entries: []Entry{}, Repeat: "off"}, Owners: map[string]string{}}
}
func (s *State) index(id string) int {
	return slices.IndexFunc(s.Entries, func(e Entry) bool { return e.ID == id })
}
func (s *State) choose(i int, gen func() string) {
	s.Playing = false
	s.Position = 0
	s.Seq = ""
	s.Current = nil
	s.Session = nil
	if i >= 0 && i < len(s.Entries) {
		id := s.Entries[i].ID
		session := gen()
		s.Current = &id
		s.Session = &session
	}
}
func (s *State) step(delta int, ended bool, gen func() string) {
	i := s.index(*s.Current)
	n := len(s.Entries)
	switch {
	case ended && s.Repeat == "one":
	case s.Shuffle && n > 1:
		i = (i + 1 + rand.IntN(n-1)) % n
	default:
		i += delta
		if i < 0 || i >= n {
			if s.Repeat == "all" {
				i = (i + n) % n
			} else if ended {
				s.choose(-1, gen)
				return
			} else {
				i = min(n-1, max(0, i))
			}
		}
	}
	s.choose(i, gen)
}
func (s *State) Apply(a Action, gen func() string) error {
	switch a.Action {
	case "replace", "append", "appendFolder":
		if len(a.Tracks) == 0 {
			return os.ErrInvalid
		}
		if a.Action == "replace" {
			s.Entries = []Entry{}
			s.choose(-1, gen)
		}
		if len(s.Entries)+len(a.Tracks) > 10000 {
			return os.ErrInvalid
		}
		start := len(s.Entries)
		for _, id := range a.Tracks {
			s.Entries = append(s.Entries, Entry{gen(), id})
		}
		if s.Current == nil {
			s.choose(start, gen)
		}
	case "select", "remove":
		i := s.index(a.Entry)
		if i < 0 {
			return os.ErrInvalid
		}
		if a.Action == "select" {
			s.choose(i, gen)
		} else {
			s.Entries = slices.Delete(s.Entries, i, i+1)
			if s.Current != nil && *s.Current == a.Entry {
				s.choose(min(i, len(s.Entries)-1), gen)
			}
		}
	case "next", "previous":
		if s.Current == nil {
			return os.ErrInvalid
		}
		delta := 1
		if a.Action == "previous" {
			delta = -1
		}
		s.step(delta, false, gen)
	case "mode":
		if a.Repeat == "" && a.Shuffle == nil {
			return os.ErrInvalid
		}
		if a.Repeat != "" {
			if !slices.Contains([]string{"one", "off", "all"}, a.Repeat) {
				return os.ErrInvalid
			}
			s.Repeat = a.Repeat
		}
		if a.Shuffle != nil {
			s.Shuffle = *a.Shuffle
		}
	case "clear":
		s.Entries = []Entry{}
		s.choose(-1, gen)
	default:
		return os.ErrInvalid
	}
	return nil
}
func (s *State) Consume(e Event, gen func() string) (bool, error) {
	seq, err := strconv.ParseUint(e.Seq, 10, 64)
	if err != nil || e.Position == nil || *e.Position < 0 || !slices.Contains([]string{"playing", "paused", "ended", "error"}, e.State) {
		return false, os.ErrInvalid
	}
	if s.Session == nil || e.Session != *s.Session || s.Current == nil || e.Entry != *s.Current {
		return false, nil
	}
	last, _ := strconv.ParseUint(s.Seq, 10, 64)
	if s.Seq != "" && seq <= last {
		return false, nil
	}
	s.Seq = e.Seq
	s.Position = *e.Position
	s.Playing = e.State == "playing"
	if e.State == "ended" {
		s.step(1, true, gen)
	}
	if e.State == "error" {
		s.Session = nil
	}
	return true, nil
}
