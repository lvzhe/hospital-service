package main

import (
	"regexp"
	"strings"
)

var compactZIP = regexp.MustCompile("^[0-9]{9}$")
var zipPattern = regexp.MustCompile("^[0-9]{5}(-[0-9]{4})?$")

const postalRegions = " AL AK AZ AR CA CO CT DE DC FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OH OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY AS GU MP PR VI AA AE AP FM MH PW "

// Address remains the display field for older clients and historical visits.
// Drafts may be incomplete. Never infer individual fields from legacy text.
func (p *Profile) normalizeAddress(submit bool) bool {
	for _, value := range []*string{&p.Street, &p.Unit, &p.City, &p.State, &p.ZIP} {
		*value = strings.TrimSpace(*value)
		if len(*value) > 256 || strings.ContainsAny(*value, "\r\n\x00") {
			return false
		}
	}
	if p.Street == "" && p.Unit == "" && p.City == "" && p.State == "" && p.ZIP == "" {
		return true
	}
	p.State = strings.ToUpper(p.State)
	if compactZIP.MatchString(p.ZIP) {
		p.ZIP = p.ZIP[:5] + "-" + p.ZIP[5:]
	}
	if submit && (p.Street == "" || p.City == "" || len(p.State) != 2 || !strings.Contains(postalRegions, " "+p.State+" ") || !zipPattern.MatchString(p.ZIP)) {
		return false
	}
	parts := []string{}
	for _, part := range []string{p.Street, p.Unit, p.City, strings.TrimSpace(p.State + " " + p.ZIP)} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	p.Address = strings.Join(parts, ", ")
	return true
}
