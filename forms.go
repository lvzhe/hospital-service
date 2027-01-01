package main

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Labels map[string]string
type Option struct {
	Code  string
	Label Labels
}
type Question struct {
	ID, Type, Group, Parent, Equals, Field string
	Label, Hint                            Labels
	Required, Unknown, Metric              bool
	Limit                                  int
	Options                                []Option
}
type Form struct {
	ID, Name, Scope, Status, By, Created string
	Revision                             int
	Questions                            []Question
}
type Answers map[string]string

func l(zh, en, es string) Labels { return Labels{"zh": zh, "en": en, "es": es} }
func seedForm() Form {
	yesNo := []Option{{"yes", l("是", "Yes", "Sí")}, {"no", l("否", "No", "No")}, {"unsure", l("不确定", "Not sure", "No sé")}}
	return Form{ID: "initial", Name: "妇产科问诊", Scope: "all", Status: "published", Revision: 1, Created: now(), By: "system", Questions: []Question{
		{ID: "sex", Field: "sex", Type: "single", Label: l("性别", "Sex", "Sexo"), Required: true, Options: []Option{{"F", l("女", "Female", "Femenino")}, {"M", l("男", "Male", "Masculino")}}},
		{ID: "height", Field: "height", Type: "height", Metric: true, Label: l("身高", "Height", "Estatura")},
		{ID: "lmp", Field: "lmp", Type: "date", Unknown: true, Label: l("末次月经第一天（LMP）", "First day of last period", "Primer día de la última menstruación")},
		{ID: "preg", Type: "single", Label: l("目前是否怀孕？", "Are you currently pregnant?", "¿Está embarazada?"), Options: yesNo, Required: true},
		{ID: "weeks", Type: "text", Parent: "preg", Equals: "yes", Label: l("已知孕周（周和天）", "Gestational age, if known (weeks and days)", "Edad gestacional, si la conoce (semanas y días)")},
		{ID: "reason", Type: "text", Label: l("请描述本次就诊原因", "What brings you in today?", "¿Cuál es el motivo de su consulta?"), Limit: 1000, Required: true},
		{ID: "allergy", Type: "text", Label: l("过敏史和正在使用的药物", "Allergies and current medications", "Alergias y medicamentos actuales")},
	}}
}
func translated(a Labels) bool {
	for _, k := range []string{"zh", "en", "es"} {
		if strings.TrimSpace(a[k]) == "" {
			return false
		}
	}
	return true
}
func validForm(f Form) bool {
	if strings.TrimSpace(f.Name) == "" || len(f.Questions) == 0 || len(f.Questions) > 150 || !one(f.Scope, "all", "first", "return") {
		return false
	}
	seen := map[string]map[string]bool{}
	fields := map[string]bool{}
	for _, q := range f.Questions {
		if one(q.ID, "", "__proto__", "constructor", "prototype") || seen[q.ID] != nil || !translated(q.Label) || !one(q.Type, "single", "text", "height", "date") || q.Limit < 0 || q.Limit > 10000 {
			return false
		}
		if q.Field != "" {
			if fields[q.Field] || map[string]string{"sex": "single", "height": "height", "lmp": "date"}[q.Field] != q.Type {
				return false
			}
			fields[q.Field] = true
		}
		if q.Parent != "" && !seen[q.Parent][q.Equals] {
			return false
		}
		seen[q.ID] = map[string]bool{}
		if q.Type == "single" {
			if len(q.Options) < 2 {
				return false
			}
			for _, o := range q.Options {
				if o.Code == "" || seen[q.ID][o.Code] || !translated(o.Label) {
					return false
				}
				seen[q.ID][o.Code] = true
			}
		}
	}
	return true
}
func dateOK(s string) bool {
	d, e := time.Parse("2006-01-02", s)
	return e == nil && !d.After(time.Now())
}

type Height struct{ Unit, Ft, In, Cm string }

func heightOK(s string, metric bool) bool {
	var h Height
	if json.Unmarshal([]byte(s), &h) != nil {
		return false
	}
	if h.Unit == "cm" && metric {
		cm, e := strconv.ParseFloat(h.Cm, 64)
		return e == nil && cm > 0 && !math.IsInf(cm, 0)
	}
	ft, e := strconv.Atoi(h.Ft)
	in, e2 := strconv.ParseFloat(h.In, 64)
	return h.Unit == "ft" && e == nil && e2 == nil && ft >= 0 && in >= 0 && in < 12 && (ft > 0 || in > 0)
}
func clean(f Form, a Answers, submit bool) (Answers, string) {
	out := Answers{}
	for _, q := range f.Questions {
		if q.Parent != "" && out[q.Parent] != q.Equals {
			continue
		}
		s := a[q.ID]
		if strings.TrimSpace(s) == "" {
			if submit && q.Required {
				return nil, q.ID
			}
			continue
		}
		if q.Type == "height" && !submit {
			var h Height
			if json.Unmarshal([]byte(s), &h) != nil || !one(h.Unit, "ft", "cm") {
				return nil, q.ID
			}
		}
		if submit {
			switch q.Type {
			case "single":
				ok := false
				for _, o := range q.Options {
					if o.Code == s {
						ok = true
					}
				}
				if !ok {
					return nil, q.ID
				}
			case "height":
				if !heightOK(s, q.Metric) {
					return nil, q.ID
				}
			case "date":
				if !(q.Unknown && one(s, "unknown", "na")) && !dateOK(s) {
					return nil, q.ID
				}
			case "text":
				if q.Limit > 0 && utf8.RuneCountInString(s) > q.Limit {
					return nil, q.ID
				}
			}
		}
		out[q.ID] = s
	}
	return out, ""
}
