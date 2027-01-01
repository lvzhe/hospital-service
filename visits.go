package main

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

type Reading struct {
	Kind, Value, Unit, By, At  string
	Systolic, Diastolic, Pulse string
}
type Report struct{ Text, Source, Number, By, At, Review, Doctor, Reviewed, Correction string }
type Order struct {
	ID, Kind, Item, Details, Lab, Status, By, At, Tracking, Carrier, Sent, Reason, Sync string
	Reports                                                                             []Report
}
type Visit struct {
	ID, Patient, Contact, Created, Submitted, Language, Status, Note, Gestation, FollowUp string
	Revision                                                                              int
	Profile                                                                               Profile
	Form                                                                                  Form
	Answers                                                                               Answers
	Readings                                                                              []Reading
	Orders                                                                                []Order
}
type Action struct {
	ReportedLb                                                                                                                    string
	Systolic, Diastolic, Pulse                                                                                                    string
	Op, ID, OrderID, Kind, Item, Details, Lab, Unit, Language, Source, Number, Correction, Carrier, Tracking, Gestation, FollowUp string
	Revision                                                                                                                      int
	Profile                                                                                                                       Profile
	Answers                                                                                                                       Answers
	Form                                                                                                                          Form
}

func order(k, item, details, lab, actor string) Order {
	return Order{ID: strings.ToUpper(uid()[:16]), Kind: k, Item: item, Details: details, Lab: lab, By: actor, At: now(), Status: "pending", Reports: []Report{}}
}
func (v *Visit) checkIn() {
	v.Status = "active"
	v.Orders = append(v.Orders, order("urine", "尿检", "", "", "system"))
}
func (v Visit) missing() []string {
	missing := []string{}
	for _, k := range []string{"weight", "bp"} {
		ok := false
		for _, r := range v.Readings {
			if r.Kind == k {
				ok = true
			}
		}
		if !ok {
			missing = append(missing, k)
		}
	}
	for _, o := range v.Orders {
		if o.Kind == "urine" && len(o.Reports) == 0 {
			missing = append(missing, "urine")
		}
	}
	return missing
}
func (s *State) newVisit(u Account) Visit {
	v := Visit{ID: uid(), Patient: u.ID, Contact: u.Contact, Created: now(), Revision: 1, Status: "draft", Answers: Answers{}, Language: "en", Orders: []Order{}, Readings: []Reading{}}
	v.Profile = s.registration(u).Profile
	scope := "first"
	for _, old := range s.Visits {
		if old.Patient == u.ID {
			scope = "return"
			v.Language = old.Language
			break
		}
	}
	for _, f := range s.Forms {
		if f.Status == "published" && f.Scope == scope {
			v.Form = f
			return v
		}
		if f.Status == "published" && f.Scope == "all" {
			v.Form = f
		}
	}
	return v
}
func cardOK(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 2800000 {
		return false
	}
	prefix, data, _ := strings.Cut(s, ",")
	b, e := base64.StdEncoding.DecodeString(data)
	return e == nil && one(prefix, "data:image/png;base64", "data:image/jpeg;base64") && prefix == "data:"+http.DetectContentType(b)+";base64"
}
func (s *State) apply(u Account, x Action) (string, string) {
	if u.Role == "admin" {
		return s.manage(u, x)
	}
	if u.Role == "patient" {
		if one(x.Op, "saveProfile", "draftProfile") {
			return s.saveRegistration(u, x)
		}
		rec := s.registration(u)
		if !rec.Complete {
			return "", "profileRequired"
		}
		// Take demographics from the account, never from an intake payload.
		x.Profile = rec.Profile
		x.Profile.ReportedLb = x.ReportedLb
	}
	if x.Op == "start" && u.Role == "patient" {
		for _, v := range s.Visits {
			if v.Patient == u.ID && one(v.Status, "draft", "submitted") {
				return v.ID, ""
			}
		}
		v := s.newVisit(u)
		if v.Form.ID == "" {
			return "", "noForm"
		}
		s.Visits = append([]Visit{v}, s.Visits...)
		return v.ID, ""
	}
	for i := range s.Visits {
		v := &s.Visits[i]
		if v.ID != x.ID {
			continue
		}
		if v.Revision != x.Revision {
			return "", "conflict"
		}
		if err := v.change(u, x); err != "" {
			return "", err
		}
		v.Revision++
		return v.ID, ""
	}
	return "", "missing"
}
func (s *State) manage(u Account, x Action) (string, string) {
	f := x.Form
	if x.Op == "newForm" {
		f.ID = uid()
		f.By = u.ID
		f.Status = "draft"
		f.Revision = 1
		f.Created = now()
		s.Forms = append([]Form{f}, s.Forms...)
		return f.ID, ""
	}
	for i := range s.Forms {
		cur := &s.Forms[i]
		if cur.ID != f.ID {
			continue
		}
		if cur.Revision != f.Revision {
			return "", "conflict"
		}
		switch {
		case x.Op == "saveForm" && cur.Status == "draft":
			cur.Name = f.Name
			cur.Scope = f.Scope
			cur.Questions = f.Questions
		case x.Op == "reviewForm" && cur.Status == "draft" && validForm(*cur):
			cur.Status = "review"
		case x.Op == "returnForm" && cur.Status == "review":
			cur.Status = "draft"
		case x.Op == "retire" && cur.Status == "published":
			cur.Status = "retired"
		case x.Op == "publish" && cur.Status == "review" && validForm(*cur):
			for j := range s.Forms {
				other := &s.Forms[j]
				if other.Status == "published" && other.Scope == cur.Scope {
					other.Status = "retired"
					other.Revision++
				}
			}
			cur.Status = "published"
			cur.Created = now()
			cur.By = u.ID
		default:
			return "", "invalidForm"
		}
		cur.Revision++
		return cur.ID, ""
	}
	return "", "missing"
}
func (v *Visit) change(u Account, x Action) string {
	if u.Role == "patient" {
		if u.ID != v.Patient || v.Status != "draft" || !one(x.Op, "save", "submit") {
			return "denied"
		}
		submit := x.Op == "submit"
		if !one(x.Language, "en", "zh", "es") {
			return "invalid"
		}
		if msg := x.Profile.normalize(submit); msg != "" {
			return msg
		}
		answers, field := clean(v.Form, x.Answers, submit)
		if field != "" {
			return "question:" + field
		}
		v.Answers = answers
		v.Language = x.Language
		v.Profile = x.Profile
		if submit {
			v.Status = "submitted"
			v.Submitted = now()
		}
		return ""
	}
	doctor := u.Role == "doctor"
	if !doctor && u.Role != "nurse" {
		return "denied"
	}
	if x.Op == "checkin" && v.Status == "submitted" {
		v.checkIn()
		return ""
	}
	if !one(v.Status, "active", "closed") {
		return "invalid"
	}
	x.Details = strings.TrimSpace(x.Details)
	if v.Status == "active" {
		switch x.Op {
		case "reading":
			r, msg := makeReading(x, u.ID)
			if msg != "" {
				return msg
			}
			v.Readings = append(v.Readings, r)
			return ""
		case "note":
			if !doctor {
				return "denied"
			}
			v.Note = x.Details
			v.Gestation = x.Gestation
			v.FollowUp = x.FollowUp
			return ""
		case "close":
			if !doctor {
				return "denied"
			}
			if len(v.missing()) != 0 {
				return "missingVitals"
			}
			v.Status = "closed"
			return ""
		case "order":
			if !doctor || !one(x.Kind, "us", "lab", "rx") || strings.TrimSpace(x.Item) == "" || x.Details == "" {
				return "invalid"
			}
			if x.Kind != "lab" {
				x.Lab = ""
			}
			v.Orders = append(v.Orders, order(x.Kind, x.Item, x.Details, x.Lab, u.ID))
			return ""
		}
	}
	for i := range v.Orders {
		o := &v.Orders[i]
		if o.ID != x.OrderID || o.Status == "cancelled" {
			continue
		}
		switch x.Op {
		case "cancel":
			if !doctor || o.Kind == "urine" || o.Status != "pending" || x.Details == "" || o.Sync != "" {
				return "denied"
			}
			o.Status = "cancelled"
			o.Reason = x.Details
		case "execute":
			if o.Status != "pending" || o.Lab != "" {
				return "invalid"
			}
			o.Status = "waiting"
			if o.Kind == "rx" {
				o.Status = "printed"
			}
		case "ship":
			if o.Lab == "" || o.Status != "pending" || x.Carrier == "" || x.Tracking == "" {
				return "invalid"
			}
			o.Tracking = x.Tracking
			o.Carrier = x.Carrier
			o.Sent = now()
			o.Status = "waiting"
		case "print":
			if o.Lab == "" && o.Kind != "rx" {
				return "invalid"
			}
		case "result":
			if o.Kind == "rx" || x.Details == "" || (o.Lab != "" && o.Status == "pending") || len(o.Reports) > 0 && x.Correction == "" {
				return "invalid"
			}
			o.Reports = append(o.Reports, Report{Text: x.Details, At: now(), By: u.ID, Source: x.Source, Number: x.Number, Correction: x.Correction})
			o.Status = "review"
		case "approve":
			if !doctor || o.Status != "review" || x.Details == "" {
				return "denied"
			}
			r := &o.Reports[len(o.Reports)-1]
			r.Doctor = u.ID
			r.Review = x.Details
			r.Reviewed = now()
			o.Status = "reviewed"
		case "sync":
			if o.Kind != "us" || o.Status != "pending" || o.Sync == "ready" {
				return "invalid"
			}
			o.Sync = "queued"
		default:
			return "invalid"
		}
		return ""
	}
	return "invalid"
}
func seedDemo(s *State) {
	for i, n := range []string{"林晓禾", "Mia Chen", "Elena Ruiz"} {
		u := Account{uid(), "patient", []string{"test@example.invalid", "demo2@example.invalid", "demo3@example.invalid"}[i]}
		s.Accounts[u.Contact] = u
		v := s.newVisit(u)
		v.Profile = Profile{Name: n, DOB: "1994-04-10", Coverage: "insured", Holder: "self", Insurance: "Demo Health", Member: "DEMO-00" + string(rune(49+i))}
		v.Answers = Answers{"reason": []string{"常规复诊", "首次问诊", "查看检查报告"}[i], "sex": "F", "preg": "unsure", "lmp": "unknown"}
		v.Status = "submitted"
		v.Submitted = now()
		if i != 1 {
			v.checkIn()
		}
		if i == 2 {
			v.Profile.FirstName = "Elena"
			v.Profile.LastName = "Ruiz"
			v.Profile.Phone = "+12135550123"
			v.Profile.Street = "123 Example St"
			v.Profile.City = "Alhambra"
			v.Profile.State = "CA"
			v.Profile.ZIP = "91801"
			v.Profile.normalizeAddress(true)
			v.Orders[0].Reports = []Report{{Text: "示例报告（模拟数据）", By: "demo", At: now()}}
			v.Orders[0].Status = "review"
		}
		s.Visits = append(s.Visits, v)
	}
}
func validReading(x Action) bool {
	_, msg := makeReading(x, "")
	return msg == ""
}

func positiveInteger(value string) bool {
	if len(value) == 0 || len(value) > 3 {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, _ := strconv.Atoi(value)
	return n > 0
}

// Store measurements from one observation together. Keep Value for legacy consumers.
func makeReading(x Action, actor string) (Reading, string) {
	r := Reading{Kind: x.Kind, Unit: x.Unit, Value: x.Details, By: actor, At: now()}
	switch x.Kind {
	case "weight":
		n, e := strconv.ParseFloat(x.Details, 64)
		if !one(x.Unit, "kg", "lb") || e != nil || !(n > 0 && n < 1e6) {
			return Reading{}, "invalid"
		}
	case "bp":
		sys, dia := x.Systolic, x.Diastolic
		if sys == "" && dia == "" {
			sys, dia, _ = strings.Cut(x.Details, "/")
		}
		if x.Unit != "mmHg" || !positiveInteger(sys) || !positiveInteger(dia) {
			return Reading{}, "pressureInvalid"
		}
		r.Systolic, r.Diastolic = sys, dia
		r.Value = sys + "/" + dia
		if x.Pulse != "" && !positiveInteger(x.Pulse) {
			return Reading{}, "pulseInvalid"
		}
		r.Pulse = x.Pulse
	case "pulse":
		if x.Unit != "bpm" || !positiveInteger(x.Pulse) || x.Systolic != "" || x.Diastolic != "" {
			return Reading{}, "pulseInvalid"
		}
		r.Value, r.Pulse = x.Pulse, x.Pulse
	default:
		return Reading{}, "invalid"
	}
	return r, ""
}
