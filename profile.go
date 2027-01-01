package main

import (
	"regexp"
	"strings"
)

type Profile struct {
	Name, FirstName, MiddleName, LastName, DOB, Phone      string
	Address, Street, Unit, City, State, ZIP                string
	ReportedLb                                             string
	Coverage, Insurance, Member, Plan, GroupNumber, Holder string
	SubscriberName, SubscriberDOB, Card, CardBack          string
}

var phoneDigits = regexp.MustCompile("^[2-9][0-9]{2}[2-9][0-9]{6}$")
var phoneSeparators = strings.NewReplacer(" ", "", "(", "", ")", "", "-", "", ".", "")

func usPhone(raw string) string {
	n := phoneSeparators.Replace(strings.TrimSpace(raw))
	if strings.HasPrefix(n, "+1") {
		n = n[2:]
	} else if len(n) == 11 && n[0] == '1' {
		n = n[1:]
	}
	if !phoneDigits.MatchString(n) {
		return ""
	}
	return "+1" + n
}

func (p Profile) dicomName() string {
	if p.LastName == "" {
		return p.Name
	}
	return strings.TrimRight(p.LastName+"^"+p.FirstName+"^"+p.MiddleName, "^")
}

func (p *Profile) normalize(submit bool) string {
	for _, x := range []*string{&p.FirstName, &p.MiddleName, &p.LastName, &p.SubscriberName, &p.Insurance, &p.Member, &p.Plan, &p.GroupNumber, &p.Phone, &p.ReportedLb} {
		*x = strings.TrimSpace(*x)
		if len(*x) > 256 || strings.ContainsAny(*x, "\r\n\x00") {
			return "invalid"
		}
	}
	if strings.ContainsAny(p.FirstName+p.MiddleName+p.LastName, "\\^=") {
		return "invalid"
	}
	if submit && (p.FirstName == "" || p.LastName == "" || !dateOK(p.DOB)) {
		return "nameInvalid"
	}
	if p.FirstName != "" || p.LastName != "" || p.MiddleName != "" {
		names := []string{}
		for _, x := range []string{p.FirstName, p.MiddleName, p.LastName} {
			if x != "" {
				names = append(names, x)
			}
		}
		p.Name = strings.Join(names, " ")
	}
	if p.Phone != "" {
		if n := usPhone(p.Phone); n != "" {
			p.Phone = n
		} else if submit {
			return "phoneInvalid"
		}
	}
	if submit && p.ReportedLb != "" && !validReading(Action{Kind: "weight", Details: p.ReportedLb, Unit: "lb"}) {
		return "weightInvalid"
	}
	if !p.normalizeAddress(submit) {
		return "addressInvalid"
	}
	if !one(p.Coverage, "", "insured", "selfPay") {
		return "invalid"
	}
	if p.Coverage != "insured" {
		p.Insurance, p.Member, p.Plan, p.GroupNumber, p.Holder, p.SubscriberName, p.SubscriberDOB, p.Card, p.CardBack = "", "", "", "", "", "", "", "", ""
	}
	if p.Holder == "self" {
		p.SubscriberName = ""
		p.SubscriberDOB = ""
	}
	if submit && p.Coverage == "insured" && (p.Insurance == "" || p.Member == "" || !one(p.Holder, "self", "spouse", "child", "other") || (p.Holder != "self" && (p.SubscriberName == "" || !dateOK(p.SubscriberDOB)))) {
		return "insuranceInvalid"
	}
	if !cardOK(p.Card) || !cardOK(p.CardBack) {
		return "card"
	}
	return ""
}

// PatientRecord is owned by one authenticated account. Visit.Profile is a
// point-in-time copy and is never used to update an existing registration.
type PatientRecord struct {
	Profile  Profile
	Revision int
	Complete bool
}

func (s *State) registration(u Account) PatientRecord {
	if rec, ok := s.Profiles[u.ID]; ok {
		return rec
	}
	// Older databases only have visit snapshots, newest first. Preserve legacy
	// text as entered and ask for confirmation if structured fields are missing.
	for _, v := range s.Visits {
		if v.Patient != u.ID {
			continue
		}
		p := v.Profile
		p.ReportedLb = ""
		if p.Coverage == "" && (p.Insurance != "" || p.Member != "" || p.Card != "" || p.Plan != "" || p.CardBack != "") {
			p.Coverage = "insured"
		}
		normalized := p
		if normalized.normalize(true) == "" {
			return PatientRecord{Profile: normalized, Complete: true}
		}
		return PatientRecord{Profile: p}
	}
	return PatientRecord{Profile: Profile{Phone: usPhone(u.Contact)}}
}

func (s *State) saveRegistration(u Account, x Action) (string, string) {
	rec := s.registration(u)
	if rec.Revision != x.Revision {
		return "", "conflict"
	}
	if rec.Complete && x.Op == "draftProfile" {
		return "", "denied"
	}
	p := x.Profile
	p.ReportedLb = ""
	complete := x.Op == "saveProfile"
	if msg := p.normalize(complete); msg != "" {
		return "", msg
	}
	if s.Profiles == nil {
		s.Profiles = map[string]PatientRecord{}
	}
	s.Profiles[u.ID] = PatientRecord{Profile: p, Revision: rec.Revision + 1, Complete: complete}
	return u.ID, ""
}
