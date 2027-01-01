package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Explicit VR little endian dataset for Orthanc's folder-based plugin.
type dataset struct{ bytes.Buffer }

func (d *dataset) field(group, tag uint16, vr, value string) {
	binary.Write(&d.Buffer, binary.LittleEndian, group)
	binary.Write(&d.Buffer, binary.LittleEndian, tag)
	d.WriteString(vr)
	if len(value)%2 != 0 {
		if vr == "UI" {
			value += "\x00"
		} else {
			value += " "
		}
	}
	binary.Write(&d.Buffer, binary.LittleEndian, uint16(len(value)))
	d.WriteString(value)
}
func (d *dataset) word(n uint32) { binary.Write(&d.Buffer, binary.LittleEndian, n) }
func writeWL(dir string, v Visit, o Order) error {
	aet := os.Getenv("STATION_AET")
	if aet == "" {
		aet = "DC3"
	}
	if dir == "" || len(aet) > 16 || len(v.Profile.dicomName()) > 64 || len(o.Item) > 64 || strings.ContainsAny(v.Profile.dicomName()+o.Item+aet, "\\\n\r") {
		return errors.New("invalid MWL settings")
	}
	var ds, step dataset
	ds.field(8, 5, "CS", "ISO_IR 192")
	ds.field(8, 0x50, "SH", o.ID)
	ds.field(16, 16, "PN", v.Profile.dicomName())
	ds.field(16, 32, "LO", v.Patient)
	ds.field(16, 48, "DA", strings.ReplaceAll(v.Profile.DOB, "-", ""))
	sex := ""
	for _, q := range v.Form.Questions {
		if q.Field == "sex" && one(v.Answers[q.ID], "M", "F", "O") {
			sex = v.Answers[q.ID]
		}
	}
	ds.field(16, 64, "CS", sex)
	ds.field(32, 13, "UI", "2.25."+new(big.Int).SetBytes([]byte(o.ID)).String())
	ds.field(0x32, 0x1060, "LO", o.Item)
	t, err := time.Parse(time.RFC3339Nano, o.At)
	if err != nil {
		return err
	}
	step.field(8, 0x60, "CS", "US")
	step.field(64, 1, "AE", aet)
	step.field(64, 2, "DA", t.Local().Format("20060102"))
	step.field(64, 3, "TM", t.Local().Format("150405"))
	step.field(64, 7, "LO", o.Item)
	step.field(64, 9, "SH", o.ID)
	ds.word(0x01000040)
	ds.WriteString("SQ\x00\x00")
	ds.word(uint32(step.Len() + 8))
	ds.word(0xe000fffe)
	ds.word(uint32(step.Len()))
	ds.Write(step.Bytes())
	ds.field(64, 0x1001, "SH", o.ID)
	file, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(ds.Bytes())
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), filepath.Join(dir, o.ID+".wl"))
}
func (a *App) export(w http.ResponseWriter, id, oid string, u Account) {
	s, n, err := a.load()
	if err != nil {
		fail(w, "db")
		return
	}
	for i, v := range s.Visits {
		if v.ID != id {
			continue
		}
		for j, o := range v.Orders {
			if o.ID != oid {
				continue
			}
			status := "ready"
			if writeWL(os.Getenv("MWL_DIR"), v, o) != nil {
				status = "failed"
			}
			s.Visits[i].Orders[j].Sync = status
			if a.commit(s, n, u, "worklist."+status, oid) != nil {
				fail(w, "conflict")
				return
			}
			respond(w, 200, id)
			return
		}
	}
	fail(w, "missing")
}
