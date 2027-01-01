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
