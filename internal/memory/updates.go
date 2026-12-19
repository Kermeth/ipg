package memory

import (
	"regexp"
	"slices"
	"strings"
)

var historical = regexp.MustCompile(`(^|[^\pL])(original(ly)?|previous(ly)?|initial(ly)?|used to|before|antes|anterior(es)?|originalmente|al principio)([^\pL]|$)`)

// Historical asks to keep the earlier account as well as any correction.
func Historical(query string) bool { return historical.MatchString(strings.ToLower(query)) }

// Only link affirmative statements with a specific subject. A payment alone
// needn't settle a debt, and two mentions of a meeting needn't be the same one.
var (
	debt        = regexp.MustCompile(`^([\pL-]+)['’]s (?:unpaid |outstanding )?debt to (?:the )?([\pL-]+) (?:stood at|was|is) `)
	paid        = regexp.MustCompile(`^([\pL-]+) paid (?:off )?(?:the )?([\pL-]+) in full(?:[., ]|$)`)
	deuda       = regexp.MustCompile(`^la deuda de ([\pL-]+) con (?:el |la )?([\pL-]+) (?:era|es|ascendía) (?:de |a )?`)
	pagada      = regexp.MustCompile(`^([\pL-]+) (?:saldó|liquidó) (?:su |la )?deuda con (?:el |la )?([\pL-]+)(?:[.,]|$)`)
	scheduled   = regexp.MustCompile(`^(?:the |la |el )?([\pL-]+(?: [\pL-]+){0,3} (?:rendezvous|meeting)|(?:cita|reunión) de [\pL-]+) (was set for|was scheduled for|moved to|was moved to|se fijó en|se trasladó a) `)
	timeWord    = regexp.MustCompile(`^(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday|lunes|martes|miércoles|jueves|viernes|sábado|domingo|dawn|sunrise|noon|dusk|sunset|moonrise|midnight|amanecer|mediodía|atardecer|medianoche|[0-9]{1,2}:[0-9]{2})$`)
	appointment = regexp.MustCompile(` (?:meeting|rendezvous|meet|cita|reunión|encuentro|se (?:reunir|ver|encontrar)(?:ían?|án?)) `)
	rescheduled = regexp.MustCompile(`^(?:(?:moved|changed|rescheduled) (?:the |their |our )?(?:meeting|rendezvous|venue|location|place)|(?:cambia|cambió|traslada|trasladó|modifica|modificó|reprograma|reprogramó) (?:el |la |su |de )(?:lugar|sitio|ubicación|cita|reunión|encuentro)) `)
	instruction = regexp.MustCompile(`^([\pL-]+) (?:instructed|directed|told) ([\pL-]+) to meet (?:him |her |them )?(?:alone )?at `)
)

// Topic identifies which accounts can be compared, independently of who
// witnessed them. The zero value means we couldn't identify a subject.
type Topic struct {
	kind, subject string
}

// CanReplace checks a newer change against an earlier account of this topic.
// Times are story minutes. Repeated directions may be separate appointments
// and a second payment should never displace a first payment.
func (t Topic) CanReplace(earlierChange bool, earlier, later int) bool {
	switch t.kind {
	case "instruction":
		return earlier >= 0 && later >= earlier && later-earlier < 24*60
	case "debt":
		return !earlierChange
	}
	return true
}

// UpdateTopic returns the subject and whether the statement revises it.
// Keep multi-sentence accounts intact since they can contain other facts.
func UpdateTopic(text string, people, tags []string) (Topic, bool) {
	s := strings.ToLower(strings.TrimSpace(text))
	if strings.ContainsAny(strings.TrimSuffix(s, "."), ".!?;") {
		return Topic{}, false
	}
	if strings.Contains(s, "debt") || strings.Contains(s, "deuda") || strings.Contains(s, "paid") {
		for _, re := range []*regexp.Regexp{debt, deuda, paid, pagada} {
			if m := re.FindStringSubmatch(s); m != nil {
				return Topic{"debt", m[1] + ":" + m[2]}, re == paid || re == pagada
			}
		}
	}
	if strings.Contains(s, "meeting") || strings.Contains(s, "rendezvous") || strings.Contains(s, "cita") || strings.Contains(s, "reunión") {
		if m := scheduled.FindStringSubmatch(s); m != nil {
			return Topic{"plan", m[1]}, strings.Contains(m[2], "moved") || m[2] == "se trasladó a"
		}
	}
	// Tags vary between extractions. Use a meeting noun or tag and a time
	// stated in the actual text. Require the same participants in both accounts.
	if len(people) != 2 {
		return Topic{}, false
	}
	if !appointment.MatchString(s) && !slices.ContainsFunc(tags, func(tag string) bool {
		switch strings.ToLower(tag) {
		case "meeting", "rendezvous", "cita", "reunión", "encuentro":
			return true
		}
		return false
	}) {
		return Topic{}, false
	}
	when := ""
	for _, w := range strings.Fields(s) {
		word := strings.Trim(w, ".,:()")
		if timeWord.MatchString(word) {
			if when != "" && when != word {
				return Topic{}, false
			}
			when = word
		}
	}
	if when == "" {
		return Topic{}, false
	}
	if m := instruction.FindStringSubmatch(s); m != nil {
		return Topic{"instruction", m[1] + ":" + m[2] + ":" + when}, true
	}
	names := slices.Clone(people)
	slices.Sort(names)
	key := Topic{"meeting", strings.Join(names, "|") + ":" + when}
	for _, name := range names {
		if verb, ok := strings.CutPrefix(s, strings.ToLower(name)+" "); ok && rescheduled.MatchString(verb) {
			return key, true
		}
	}
	if strings.Contains(s, " to meet ") || strings.Contains(s, " en ") || strings.Contains(s, " at ") {
		return key, false
	}
	return Topic{}, false
}
