// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// A small, valid catalogue used as the base; tests mutate a copy of it.
func base() fstest.MapFS {
	return fstest.MapFS{
		"world.yaml": &fstest.MapFile{Data: []byte(`
epoch: 2049-01-01T00:00:00Z
start:
  links: [test-1, central-bank]
  bank: central-bank
  software:
    - { id: pass_breaker, version: 1 }
`)},
		"software.yaml": &fstest.MapFile{Data: []byte(`
software:
  - id: pass_breaker
    name: PassBreaker
    description: Opens the password layer.
    versions:
      - { version: 1, price: 1000, size_mb: 2, cpu_mhz: 0, ram_mb: 0 }
      - { version: 2, price: 3000, size_mb: 3, cpu_mhz: 0, ram_mb: 0, gives: tries more at once }
`)},
		"orgs/academy.yaml": &fstest.MapFile{Data: []byte(`
id: academy
name: Riverside Academy
type: DARKNODE_TEST
faction: ""
location: { x: 42, y: 38 }
servers:
  - id: test-1
    name: Practice Machine
    ip: 10.0.0.1
    security: 1
    files:
      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }
`)},
		"orgs/bank.yaml": &fstest.MapFile{Data: []byte(`
id: bank
name: Central Bank
type: BANK
faction: CORPORATE
location: { x: 60, y: 30 }
servers:
  - id: central-bank
    name: Central Bank
    ip: 172.16.1.1
    security: 6
    proxy: true
    firewall: true
    monitor: true
`)},
	}
}

func TestLoadValid(t *testing.T) {
	w, err := Load(base())
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Orgs) != 2 || len(w.Servers) != 2 || len(w.Software) != 1 {
		t.Fatalf("counts: orgs=%d servers=%d software=%d", len(w.Orgs), len(w.Servers), len(w.Software))
	}
	if w.Orgs[0].ID != "academy" || w.Orgs[1].ID != "bank" {
		t.Errorf("orgs not sorted by id: %s, %s", w.Orgs[0].ID, w.Orgs[1].ID)
	}
	s, ok := w.ServerByID("test-1")
	if !ok || !s.Type().Public() == false {
		// DARKNODE_TEST is not public; Public() must be false.
		if !ok {
			t.Fatal("test-1 not found")
		}
	}
	if s.Type().Public() {
		t.Error("DARKNODE_TEST should not be public")
	}
	if _, ok := w.ServerByIP(s.IP); !ok {
		t.Error("server not indexed by IP")
	}
	if w.Start.Bank == nil || w.Start.Bank.ID != "central-bank" {
		t.Error("start bank not resolved")
	}
	if len(w.Start.Software) != 1 || w.Start.Software[0] != (SoftwareRef{ID: "pass_breaker", Version: 1}) {
		t.Errorf("start software: %+v", w.Start.Software)
	}
	if !w.Epoch.Equal(w.Epoch.UTC()) {
		t.Error("epoch not in UTC")
	}
}

// TestProcessorsLoadSlowestFirst: hardware.yaml is what the shop sells, and a
// world without it sells no hardware at all.
func TestProcessorsLoadSlowestFirst(t *testing.T) {
	w, err := Load(base())
	if err != nil {
		t.Fatal(err)
	}
	if len(w.CPUs) != 0 {
		t.Errorf("a world with no hardware.yaml sells %+v", w.CPUs)
	}

	fs := base()
	fs["hardware.yaml"] = &fstest.MapFile{Data: []byte(`
cpu:
  - { mhz: 3000, price: 4000 }
  - { mhz: 4000, price: 9000 }
`)}
	w, err = Load(fs)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.CPUs) != 2 || w.CPUs[0] != (Part{Size: 3000, Price: 4000}) || w.CPUs[1] != (Part{Size: 4000, Price: 9000}) {
		t.Errorf("processors for sale %+v", w.CPUs)
	}
	if len(w.RAM) != 0 {
		t.Errorf("a hardware.yaml with no memory sells %+v", w.RAM)
	}
}

// TestABadProcessorIsRefused: every processor costs something, and each is
// faster than the one before it, so that "the next one up" is never unclear.
func TestABadProcessorIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"free":        {"cpu:\n  - { mhz: 3000, price: 0 }\n", "must both be more than nothing"},
		"slower":      {"cpu:\n  - { mhz: 4000, price: 9000 }\n  - { mhz: 3000, price: 4000 }\n", "must be more than the 4000 MHz before it"},
		"same":        {"cpu:\n  - { mhz: 3000, price: 4000 }\n  - { mhz: 3000, price: 5000 }\n", "must be more than the 3000 MHz before it"},
		"less memory": {"ram:\n  - { mb: 16384, price: 16000 }\n  - { mb: 8192, price: 6000 }\n", "must be more than the 16384 MB before it"},
		"free memory": {"ram:\n  - { mb: 8192, price: 0 }\n", "must both be more than nothing"},
	} {
		fs := base()
		fs["hardware.yaml"] = &fstest.MapFile{Data: []byte(c.body)}
		_, err := Load(fs)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", name, err, c.want)
		}
	}
}

func TestLoadReportsManyProblems(t *testing.T) {
	cases := map[string]struct {
		file, body, want string
	}{
		"public ip": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data), "10.0.0.1", "8.8.8.8", 1),
			"public internet address"},
		"bad security": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data), "security: 1", "security: 11", 1),
			"must be from 1 to 10"},
		"unknown type": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data), "DARKNODE_TEST", "WORKSHOP", 1),
			"unknown type"},
		"duplicate ip": {"orgs/bank.yaml",
			strings.Replace(string(base()["orgs/bank.yaml"].Data), "172.16.1.1", "10.0.0.1", 1),
			"also the address of"},
		"start bank not a bank": {"world.yaml",
			strings.Replace(string(base()["world.yaml"].Data), "bank: central-bank", "bank: test-1", 1),
			"is not a bank"},
		"unknown start software": {"world.yaml",
			strings.Replace(string(base()["world.yaml"].Data), "id: pass_breaker, version: 1", "id: ghost, version: 1", 1),
			"unknown program"},
		// The state's own organisations are the government's faction, and
		// nothing else is.
		"state of no faction": {"orgs/police.yaml",
			strings.Replace(string(policed(func(s string) string { return s })["orgs/police.yaml"].Data), "faction: GOVERNMENT\n", "", 1),
			"the state's own organisations, and nothing else, belong to the GOVERNMENT faction"},
		"government of a bank": {"orgs/bank.yaml",
			strings.Replace(string(base()["orgs/bank.yaml"].Data), "faction: CORPORATE", "faction: GOVERNMENT", 1),
			"the state's own organisations, and nothing else, belong to the GOVERNMENT faction"},
		// The police who book an agent keep criminal records somewhere real.
		"unknown police": {"world.yaml",
			strings.Replace(string(base()["world.yaml"].Data), "epoch: 2049-01-01T00:00:00Z", "epoch: 2049-01-01T00:00:00Z\npolice: ghost", 1),
			"police names unknown server"},
		"police without records": {"world.yaml",
			strings.Replace(string(base()["world.yaml"].Data), "epoch: 2049-01-01T00:00:00Z", "epoch: 2049-01-01T00:00:00Z\npolice: test-1", 1),
			"keeps no criminal records"},
		"filename mismatch": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data), "id: academy", "id: school", 1),
			"must be named school.yaml"},
		// `run new` starts a run and `run <program>` sets a program to work,
		// so a program called "new" would make one of the two unreachable.
		"program called new": {"software.yaml",
			strings.Replace(string(base()["software.yaml"].Data), "id: pass_breaker", "id: new", 1),
			"keeps that word"},
		"reach beyond ten": {"software.yaml",
			strings.Replace(string(base()["software.yaml"].Data), "ram_mb: 0 }\n      - { version: 2", "ram_mb: 0, reach: 11 }\n      - { version: 2", 1),
			"must be from 1 to 10"},
		"reach going down": {"software.yaml",
			strings.Replace(strings.Replace(string(base()["software.yaml"].Data), "ram_mb: 0 }\n      - { version: 2", "ram_mb: 0, reach: 7 }\n      - { version: 2", 1),
				"size_mb: 3, cpu_mhz: 0, ram_mb: 0,", "size_mb: 3, cpu_mhz: 0, ram_mb: 0, reach: 4,", 1),
			"reaches no further than the version before it"},
		"a limit after every server": {"software.yaml",
			strings.Replace(string(base()["software.yaml"].Data), "size_mb: 3, cpu_mhz: 0, ram_mb: 0,", "size_mb: 3, cpu_mhz: 0, ram_mb: 0, reach: 4,", 1),
			"reaches no further than the version before it"},
		// An encrypted login is only for the best-defended servers.
		"encryption below security seven": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data), "    security: 1\n", "    security: 1\n    encryption: true\n", 1),
			"encryption is for servers of security 7 and up"},
		// A newer version that reaches no further says what else it is for.
		"a version that gives nothing": {"software.yaml",
			strings.Replace(string(base()["software.yaml"].Data), ", gives: tries more at once", "", 1),
			"so it must say what it gives"},
		"a version that gives at length": {"software.yaml",
			strings.Replace(string(base()["software.yaml"].Data), "gives: tries more at once",
				"gives: tries more at once and keeps trying long after anybody would have stopped", 1),
			"one line of at most 60 characters"},
		"unknown yaml key": {"orgs/academy.yaml",
			string(base()["orgs/academy.yaml"].Data) + "colour: green\n",
			"field colour not found"},
		// A record's fields are typed by the player, so the catalogue may only
		// hold what can be typed.
		"field name not typeable": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data),
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`,
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }
      - path: /records/one.rec
        size_mb: 1
        fields:
          - { name: Status, value: active }`, 1),
			"must be lower case letters"},
		"field twice": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data),
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`,
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }
      - path: /records/one.rec
        size_mb: 1
        fields:
          - { name: status, value: active }
          - { name: status, value: closed }`, 1),
			"appears twice in the record"},
		"field value not typeable": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data),
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`,
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }
      - path: /records/one.rec
        size_mb: 1
        fields:
          - { name: status, value: "say \"hi\"" }`, 1),
			"cannot be typed into a field"},
		"wanted value held already": {"orgs/academy.yaml",
			strings.Replace(string(base()["orgs/academy.yaml"].Data),
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`,
				`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }
      - path: /records/one.rec
        size_mb: 1
        fields:
          - { name: status, value: active, wanted: [active, closed] }`, 1),
			"is the value the field holds already"},
		// A daily file names its day, or every day's would be one file.
		"daily without its day": {"orgs/bank.yaml", daily("/data/report.txt", 1),
			"must name its day with {date}"},
		"daily not a path": {"orgs/bank.yaml", daily("data/report-{date}.txt", 1),
			"must be an absolute, clean file path"},
		"daily not clean": {"orgs/bank.yaml", daily("/data/../report-{date}.txt", 1),
			"must be an absolute, clean file path"},
		"daily empty": {"orgs/bank.yaml", daily("/data/report-{date}.txt", 0),
			"size_mb 0 must be at least 1"},
		"daily twice": {"orgs/bank.yaml", daily("/data/report-{date}.txt", 1) + `
      - path: /data/report-{date}.txt
        size_mb: 2`,
			"appears twice on the server"},
		// A line somebody else left says when, what and from where.
		"log line without a time": {"orgs/bank.yaml", logged("{ when: yesterday, action: READ, from: 203.0.113.77 }"),
			"must be a time like"},
		"log line time past the second": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00.5Z, action: READ, from: 203.0.113.77 }"),
			"must be a time like"},
		// A line is known by when it was written, so no two share the time.
		"log lines at one time": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00Z, action: READ, from: 203.0.113.77 }\n" +
			"      - { when: 2048-12-28T04:12:00+01:00, action: COPY, from: 203.0.113.77 }"),
			"is the time of another line"},
		"log line action not a word": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00Z, action: read, from: 203.0.113.77 }"),
			"must be a word in capitals"},
		"log line from no address": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00Z, action: READ, from: somewhere }"),
			"must be an IPv4 address"},
		"log line from a public address": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00Z, action: READ, from: 8.8.8.8 }"),
			"is a public internet address"},
		"log line from the server itself": {"orgs/bank.yaml", logged("{ when: 2048-12-28T03:12:00Z, action: READ, from: 172.16.1.1 }"),
			"is the server's own address"},
		// Nobody is framed where anybody may read, or where nobody looks.
		"people on the practice machine": {"orgs/academy.yaml",
			string(base()["orgs/academy.yaml"].Data) + `    people:
      - { name: Ann Teach, role: teacher, home: /home/ateach }`,
			"has no people to frame"},
		// A home is found by what is in it.
		"home holds nothing": {"orgs/bank.yaml", staffed(`
      - { name: Ann Teller, role: cashier, home: /home/nobody }`),
			"holds none of the server's files"},
		"home inside another": {"orgs/bank.yaml", staffed(`
      - { name: Ann Teller, role: cashier, home: /home/ateller }
      - { name: Bob Clerk, role: clerk, home: /home/ateller/bob }`),
			"is inside"},
		"person twice": {"orgs/bank.yaml", staffed(`
      - { name: Ann Teller, role: cashier, home: /home/ateller }
      - { name: Ann Teller, role: clerk, home: /home/bclerk }`),
			"appears twice on the server"},
		// `plant <name>` finds a piece of evidence by its name alone.
		"evidence name not typeable": {"orgs/bank.yaml", staffed(`
      - name: Ann Teller
        role: cashier
        home: /home/ateller
        evidence:
          - { name: Cash Count.xls, size_mb: 1, content: A count. }`),
			"must be a file name"},
		"evidence twice on a server": {"orgs/bank.yaml", staffed(`
      - name: Ann Teller
        role: cashier
        home: /home/ateller
        evidence:
          - { name: count.xls, size_mb: 1, content: A count. }
      - name: Bob Clerk
        role: clerk
        home: /home/bclerk
        evidence:
          - { name: count.xls, size_mb: 1, content: Another count. }`),
			"is the name of other evidence"},
		// Two servers on top of each other on the map cannot be told apart,
		// nor clicked one without the other.
		"servers too close": {"orgs/bank.yaml",
			strings.Replace(string(base()["orgs/bank.yaml"].Data), "location: { x: 60, y: 30 }", "location: { x: 44, y: 36 }", 1),
			"apart on the map"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fsys := base()
			fsys[tc.file] = &fstest.MapFile{Data: []byte(tc.body)}
			_, err := Load(fsys)
			if err == nil {
				t.Fatalf("the bad catalogue was accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error does not mention %q:\n%v", tc.want, err)
			}
		})
	}
}

// TestAnEncryptedServerLoads: a server of security 7 and up may have an
// encrypted login.
func TestAnEncryptedServerLoads(t *testing.T) {
	fsys := base()
	bank := strings.Replace(string(fsys["orgs/bank.yaml"].Data), "    security: 6\n", "    security: 7\n    encryption: true\n", 1)
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(bank)}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := w.ServerByID("central-bank"); !s.Encryption {
		t.Error("the bank's encryption did not load")
	}
}

// TestAVersionSaysWhatItGives: what a version gives loads with it.
func TestAVersionSaysWhatItGives(t *testing.T) {
	w, err := Load(base())
	if err != nil {
		t.Fatal(err)
	}
	sw, _ := w.SoftwareByID("pass_breaker")
	if v, _ := sw.Version(2); v.Gives != "tries more at once" {
		t.Errorf("version 2 gives %q", v.Gives)
	}
	if v, _ := sw.Version(1); v.Gives != "" {
		t.Errorf("version 1, which says nothing, gives %q", v.Gives)
	}
}

// logged is the base bank with one line somebody else left in its log.
func logged(line string) string {
	return string(base()["orgs/bank.yaml"].Data) + "    log:\n      - " + line
}

// TestALogLineLoadsAsSomebodyElsesVisit: a line in a server's catalogue log
// is a visit before any run's: when, what, and the address it came from.
func TestALogLineLoadsAsSomebodyElsesVisit(t *testing.T) {
	fsys := base()
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(logged("{ when: 2048-12-28T03:12:00Z, action: COPY, from: 203.0.113.77 }"))}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := w.ServerByID("central-bank")
	if len(s.Log) != 1 {
		t.Fatalf("the bank's log holds %d lines", len(s.Log))
	}
	l := s.Log[0]
	if !l.When.Equal(time.Date(2048, 12, 28, 3, 12, 0, 0, time.UTC)) || l.Action != "COPY" || l.From.String() != "203.0.113.77" {
		t.Errorf("the line loaded as %+v", l)
	}
}

// daily is the base bank writing one file a day at the path given.
func daily(path string, sizeMB int) string {
	return string(base()["orgs/bank.yaml"].Data) + fmt.Sprintf(`    daily:
      - path: %s
        size_mb: %d
        sensitive: true
        content: The day's business.`, path, sizeMB)
}

// TestADailyFileLoadsAsTheDayItNames: a daily file is a template, and on a
// day of the game's clock it is the file with that day in its path and its
// content.
func TestADailyFileLoadsAsTheDayItNames(t *testing.T) {
	fsys := base()
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(daily("/data/report-{date}.txt", 500000))}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := w.ServerByID("central-bank")
	if len(s.Daily) != 1 {
		t.Fatalf("the bank writes %d daily files", len(s.Daily))
	}
	f := s.Daily[0].On(time.Date(2049, 2, 6, 17, 30, 0, 0, time.UTC))
	if f.Path != "/data/report-2049-02-06.txt" || f.SizeMB != 500000 || !f.Sensitive || f.Content != "The day's business." {
		t.Errorf("on the 6th of February the daily file is %+v", f)
	}
}

// staffed is the base bank with two people's files on it and the people
// given, for the tests of people.
func staffed(people string) string {
	return string(base()["orgs/bank.yaml"].Data) + `    files:
      - { path: /home/ateller/rota.txt, size_mb: 1, content: "Monday to Friday." }
      - { path: /home/bclerk/notes.txt, size_mb: 1, content: "Ask about the vault." }
    people:` + people
}

// TestPeopleLoadWithTheirEvidence: a person comes with their home, which
// holds their files, and the evidence a client may send against them.
func TestPeopleLoadWithTheirEvidence(t *testing.T) {
	fsys := base()
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(staffed(`
      - name: Ann Teller
        role: cashier
        home: /home/ateller
        evidence:
          - { name: count.xls, size_mb: 1, content: "A count, short." }
      - { name: Bob Clerk, role: clerk, home: /home/bclerk }`))}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := w.ServerByID("central-bank")
	ann, ok := s.Person("Ann Teller")
	if !ok || ann.Home != "/home/ateller" || len(ann.Evidence) != 1 || ann.Evidence[0].Name != "count.xls" {
		t.Fatalf("Ann Teller loaded as %+v (%v)", ann, ok)
	}
	if bob, _ := s.Person("Bob Clerk"); len(bob.Evidence) != 0 {
		t.Errorf("Bob Clerk loaded as %+v", bob)
	}
	for path, want := range map[string]bool{
		"/home/ateller/rota.txt": true, "/home/ateller/a/b.txt": true,
		"/home/ateller": false, "/home/atellerx/c.txt": false, "/home/bclerk/notes.txt": false,
	} {
		if got := ann.Holds(path); got != want {
			t.Errorf("Ann Teller holds %s: %v, want %v", path, got, want)
		}
	}
}

// TestARecordLoadsWithItsFields: a file of the catalogue that is a record
// carries its fields, in order, with the values a contract may ask for.
func TestARecordLoadsWithItsFields(t *testing.T) {
	fsys := base()
	old := `      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`
	fsys["orgs/academy.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(
		string(fsys["orgs/academy.yaml"].Data), old, old+`
      - path: /records/one.rec
        size_mb: 1
        fields:
          - { name: status, value: active, wanted: [suspended, closed] }
          - { name: employer, value: Riverside Academy }`, 1))}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := w.ServerByID("test-1")
	var record File
	for _, f := range s.Files {
		if f.Path == "/records/one.rec" {
			record = f
		}
	}
	status, ok := record.Field("status")
	if len(record.Fields) != 2 || !ok || status.Value != "active" || len(status.Wanted) != 2 {
		t.Errorf("the record loaded as %+v", record)
	}
}

// keyed is the base world with a key layer on the Central Bank: the key is
// kept on Ada Byrne's own computer, and the staff list on the bank's weaker
// Staff Office reveals where that is. change edits the files' text first.
func keyed(change func(string) string) fstest.MapFS {
	fsys := base()
	bank := strings.Replace(string(fsys["orgs/bank.yaml"].Data), "    monitor: true\n", `    monitor: true
    key: { admin: Ada Byrne, holder: home-1, path: /keys/bank.key, issuer: bank-staff }
  - id: bank-staff
    name: Central Bank, Staff Office
    ip: 172.16.1.2
    security: 3
    location: { x: 70, y: 40 }
    files:
      - { path: /staff/list.txt, size_mb: 1, content: "Who works here, and where.", reveals: [home-1] }
`, 1)
	home := `
id: home
name: Ada Byrne
type: LAN_HOST
faction: ""
location: { x: 20, y: 70 }
servers:
  - id: home-1
    name: Ada Byrne's computer
    ip: 192.168.7.2
    security: 3
    files:
      - { path: /keys/bank.key, size_mb: 1, sensitive: true, content: "A private key." }
`
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(change(bank))}
	fsys["orgs/home.yaml"] = &fstest.MapFile{Data: []byte(change(home))}
	return fsys
}

// TestAKeyLayerNamesWhereItsKeyIs: a key layer names the administrator, the
// machine their key is kept on and the file, and the organisation's weaker
// machine where the staff list reveals that machine.
func TestAKeyLayerNamesWhereItsKeyIs(t *testing.T) {
	w, err := Load(keyed(func(s string) string { return s }))
	if err != nil {
		t.Fatal(err)
	}
	bank, _ := w.ServerByID("central-bank")
	k := bank.Key
	if k == nil || k.Admin != "Ada Byrne" || k.Holder.ID != "home-1" || k.Path != "/keys/bank.key" || k.Issuer.ID != "bank-staff" {
		t.Fatalf("the bank's key layer loaded as %+v", k)
	}
	staff, _ := w.ServerByID("bank-staff")
	if staff.Key != nil {
		t.Error("the Staff Office has a key layer of its own")
	}
	if f := staff.Files[0]; len(f.Reveals) != 1 || f.Reveals[0].ID != "home-1" {
		t.Errorf("the staff list reveals %v", f.Reveals)
	}
}

// TestAKeyLayerIsRefusedWhenTheHuntCannotEnd: a key layer whose machines are
// not there, or that no file leads to, is refused, and so is a file that
// reveals what is not there.
func TestAKeyLayerIsRefusedWhenTheHuntCannotEnd(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"no admin":            {"admin: Ada Byrne", "admin: ''", "admin is empty"},
		"no such holder":      {"holder: home-1", "holder: nowhere", `holder "nowhere" is no server`},
		"kept on itself":      {"holder: home-1", "holder: central-bank", "cannot be kept on the server it opens"},
		"no key file":         {"path: /keys/bank.key, issuer", "path: /keys/other.key, issuer", "keeps no file at"},
		"no such issuer":      {"issuer: bank-staff", "issuer: nowhere", `issuer "nowhere" is no server`},
		"issuer elsewhere":    {"issuer: bank-staff", "issuer: home-1", "must be a weaker machine of the same organisation"},
		"issuer no weaker":    {"    security: 3\n    location: { x: 70", "    security: 6\n    location: { x: 70", "must be a weaker machine of the same organisation"},
		"nothing leads there": {", reveals: [home-1]", "", "nothing on bank-staff reveals home-1"},
		"reveals nothing":     {"reveals: [home-1]", "reveals: [nowhere]", `reveals unknown server "nowhere"`},
		"reveals itself":      {"reveals: [home-1]", "reveals: [bank-staff]", "reveals the server it is on"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(keyed(func(s string) string { return strings.Replace(s, c.from, c.to, 1) }))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// banked is the base world with accounts on the Central Bank, listed by a
// file of its own; change edits the bank's text first.
func banked(change func(string) string) fstest.MapFS {
	fsys := base()
	bank := string(fsys["orgs/bank.yaml"].Data) + `    files:
      - { path: /data/accounts.db, size_mb: 500000, sensitive: true, content: Every account. }
    accounts:
      file: /data/accounts.db
      list:
        - { number: 4417-2209, holder: Edwin Marr, balance: 8400 }
        - { number: 5130-0071, holder: Ines Ruiz, balance: 1200 }
`
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(change(bank))}
	return fsys
}

// TestABankHoldsAccounts: a bank's server holds accounts, each with its
// number, holder and what it holds at the start of a day.
func TestABankHoldsAccounts(t *testing.T) {
	w, err := Load(banked(func(s string) string { return s }))
	if err != nil {
		t.Fatal(err)
	}
	bank, _ := w.ServerByID("central-bank")
	if bank.Accounts == nil || bank.Accounts.File != "/data/accounts.db" || len(bank.Accounts.List) != 2 {
		t.Fatalf("the bank's accounts loaded as %+v", bank.Accounts)
	}
	if a, ok := bank.Accounts.Account("4417-2209"); !ok || a.Holder != "Edwin Marr" || a.Balance != 8400 {
		t.Errorf("account 4417-2209 is %+v", a)
	}
	if _, ok := bank.Accounts.Account("0000-0000"); ok {
		t.Error("an account nobody holds was found")
	}
}

// TestAccountsAreRefusedWhereTheyCannotBe: accounts anywhere but a bank, a
// list in a file the server does not keep, and accounts without a proper
// number, a holder or anything in them.
func TestAccountsAreRefusedWhereTheyCannotBe(t *testing.T) {
	for name, c := range map[string]struct{ from, to, want string }{
		"not a bank":     {"type: BANK", "type: CORPORATE", "only a bank holds accounts"},
		"no such file":   {"file: /data/accounts.db", "file: /data/none.db", `file "/data/none.db" is not on the server`},
		"no accounts":    {"        - { number: 4417-2209, holder: Edwin Marr, balance: 8400 }\n        - { number: 5130-0071, holder: Ines Ruiz, balance: 1200 }\n", "        []\n", "no accounts"},
		"a bad number":   {"number: 4417-2209", "number: 44172209", "must be four digits, a hyphen and four more"},
		"a number twice": {"number: 5130-0071", "number: 4417-2209", `number "4417-2209" appears twice`},
		"no holder":      {"holder: Ines Ruiz", "holder: ''", "holder is empty"},
		"nothing in it":  {"balance: 1200", "balance: 0", "balance 0 must be at least 1"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(banked(func(s string) string { return strings.Replace(s, c.from, c.to, 1) }))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// policed is the base world with a city police force keeping criminal
// records on its terminal, backed up each night to its archive, with change
// applied to the force's file.
func policed(change func(string) string) fstest.MapFS {
	fsys := base()
	fsys["orgs/police.yaml"] = &fstest.MapFile{Data: []byte(change(`
id: police
name: City Police
type: CRIMINAL_DATABASE
faction: GOVERNMENT
location: { x: 20, y: 70 }
servers:
  - id: police-records
    name: City Police, Records
    ip: 172.16.40.1
    security: 5
    files:
      - { path: /records/criminal.db, size_mb: 500000, sensitive: true, content: Everybody on file. }
    criminal:
      file: /records/criminal.db
      backup: { server: police-archive, file: /backup/criminal.db }
      list:
        - { person: Owen Pryce, entries: ["2047-03 theft of a vehicle", "2048-11 assault"] }
        - { person: Tilda Vale, entries: ["2046-08 fraud"] }
  - id: police-archive
    name: City Police, Archive
    ip: 172.16.40.7
    security: 4
    location: { x: 28, y: 76 }
    files:
      - { path: /backup/criminal.db, size_mb: 200000, sensitive: true, content: Last night's copy of everybody on file. }
`))}
	return fsys
}

// TestACriminalDatabaseKeepsRecords: a criminal database's server keeps
// people's records, each with what they were convicted of, and names the
// server it backs them up to, which knows whose records it keeps.
func TestACriminalDatabaseKeepsRecords(t *testing.T) {
	w, err := Load(policed(func(s string) string { return s }))
	if err != nil {
		t.Fatal(err)
	}
	records, _ := w.ServerByID("police-records")
	archive, _ := w.ServerByID("police-archive")
	c := records.Criminal
	if c == nil || c.File != "/records/criminal.db" || c.Backup != archive || c.BackupFile != "/backup/criminal.db" || len(c.List) != 2 {
		t.Fatalf("the police's records loaded as %+v", c)
	}
	if archive.BacksUp != records || archive.Criminal != nil {
		t.Errorf("the archive backs up %v and keeps %+v", archive.BacksUp, archive.Criminal)
	}
	if r, ok := c.Record("owen pryce"); !ok || r.Person != "Owen Pryce" || len(r.Entries) != 2 {
		t.Errorf("Owen Pryce's record is %+v", r)
	}
	if _, ok := c.Record("Ada Byrne"); ok {
		t.Error("a record nobody has was found")
	}
}

// TestCriminalRecordsAreRefusedWhereTheyCannotBe: records anywhere but a
// criminal database, a list in a file the server does not keep, records
// without a person or anything in them, a person twice, and a backup that
// is no server, is the server itself, belongs to somebody else, keeps no
// such file, or backs up another server already.
func TestCriminalRecordsAreRefusedWhereTheyCannotBe(t *testing.T) {
	second := `
  - id: police-desk
    name: City Police, Desk
    ip: 172.16.40.9
    security: 4
    location: { x: 12, y: 64 }
    files:
      - { path: /records/desk.db, size_mb: 1, content: The desk's own. }
    criminal:
      file: /records/desk.db
      backup: { server: police-archive, file: /backup/criminal.db }
      list:
        - { person: Ann Clerk, entries: ["2045-01 theft"] }
`
	for name, c := range map[string]struct{ from, to, want string }{
		"not a criminal database": {"type: CRIMINAL_DATABASE", "type: CORPORATE", "only a criminal database keeps criminal records"},
		"no such file":            {"      file: /records/criminal.db", "      file: /records/none.db", `file "/records/none.db" is not on the server`},
		"no records": {"        - { person: Owen Pryce, entries: [\"2047-03 theft of a vehicle\", \"2048-11 assault\"] }\n        - { person: Tilda Vale, entries: [\"2046-08 fraud\"] }\n",
			"        []\n", "no records"},
		"no person":          {"person: Tilda Vale", "person: ''", "person is empty"},
		"a person twice":     {"person: Tilda Vale", "person: owen pryce", `"owen pryce" has two records`},
		"no entries":         {`entries: ["2046-08 fraud"]`, "entries: []", "a record needs entries, none of them empty"},
		"an empty entry":     {`entries: ["2046-08 fraud"]`, `entries: [" "]`, "a record needs entries, none of them empty"},
		"backup no server":   {"server: police-archive", "server: nowhere", `server "nowhere" is no server`},
		"backup itself":      {"server: police-archive", "server: police-records", "cannot be backed up to the server that keeps them"},
		"backup elsewhere":   {"server: police-archive", "server: central-bank", "central-bank is not a server of the same organisation"},
		"backup no file":     {"backup: { server: police-archive, file: /backup/criminal.db }", "backup: { server: police-archive, file: /backup/none.db }", `police-archive keeps no file at "/backup/none.db"`},
		"one archive, twice": {"  - id: police-archive", second + "  - id: police-archive", "police-archive backs up another server's records already"},
		"a keeper as a backup": {"  - id: police-archive", strings.Replace(second, "server: police-archive, file: /backup/criminal.db", "server: police-records, file: /records/criminal.db", 1) + "  - id: police-archive",
			"police-records keeps criminal records of its own"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(policed(func(s string) string { return strings.Replace(s, c.from, c.to, 1) }))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// schooled is the base world with a university keeping its students'
// transcripts on its computing server, listed in an index, with change
// applied to the university's file.
func schooled(change func(string) string) fstest.MapFS {
	fsys := base()
	fsys["orgs/university.yaml"] = &fstest.MapFile{Data: []byte(change(`
id: university
name: Ellis University
type: UNIVERSITY
faction: ACADEMIC
location: { x: 80, y: 20 }
servers:
  - id: uni-cs
    name: Ellis University, Computing
    ip: 192.0.2.10
    security: 3
    transcript_index: /academic/records.db
    files:
      - { path: /academic/records.db, size_mb: 200000, sensitive: true, content: Student records. }
      - path: /academic/transcripts/2047-0193.rec
        size_mb: 1
        sensitive: true
        content: Ivo Brandl, computing, third year.
        transcript: Ivo Brandl
        fields:
          - { name: cs211, value: C }
          - { name: cs340, value: D }
          - { name: cs455, value: C }
          - { name: cs480, value: B }
      - path: /academic/transcripts/2047-0218.rec
        size_mb: 1
        sensitive: true
        content: Nora Feld, computing, second year.
        transcript: Nora Feld
        fields:
          - { name: cs211, value: A }
          - { name: cs340, value: B }
`))}
	return fsys
}

// TestAUniversityKeepsTranscripts: a university's server keeps its
// students' transcripts, each a record whose fields are marks, and lists
// them in an index; a transcript is found by its student's name in any case.
func TestAUniversityKeepsTranscripts(t *testing.T) {
	w, err := Load(schooled(func(s string) string { return s }))
	if err != nil {
		t.Fatal(err)
	}
	cs, _ := w.ServerByID("uni-cs")
	if cs.TranscriptIndex != "/academic/records.db" {
		t.Errorf("the index is %q", cs.TranscriptIndex)
	}
	f, ok := cs.TranscriptOf("ivo brandl")
	if !ok || f.Path != "/academic/transcripts/2047-0193.rec" || f.Transcript != "Ivo Brandl" || len(f.Fields) != 4 {
		t.Errorf("Ivo Brandl's transcript is %+v", f)
	}
	if _, ok := cs.TranscriptOf("Ada Byrne"); ok {
		t.Error("a transcript nobody has was found")
	}
	if index, _ := cs.TranscriptOf(""); index.Path != "" {
		t.Errorf("a file that is no transcript was found as one: %+v", index)
	}
	for mark, want := range map[string]int{"A": 4, "B": 3, "C": 2, "D": 1, "F": 0} {
		if p, ok := MarkPoints(mark); !ok || p != want {
			t.Errorf("%s counts for %d (%v), want %d", mark, p, ok, want)
		}
	}
	for _, notMark := range []string{"E", "a", "A+", ""} {
		if _, ok := MarkPoints(notMark); ok {
			t.Errorf("%q is taken for a mark", notMark)
		}
	}
}

// TestTranscriptsAreRefusedWhereTheyCannotBe: a transcript is a
// university's, names a student of its own, holds at least two marks from A
// to F that no contract asks for by value; a server keeping transcripts
// lists them in an index of its own that is no transcript, and an index
// lists some.
func TestTranscriptsAreRefusedWhereTheyCannotBe(t *testing.T) {
	library := `  - id: uni-library
    name: Ellis University, Library
    ip: 192.0.2.11
    security: 2
    location: { x: 88, y: 28 }
    transcript_index: /pub/catalogue.txt
    files:
      - { path: /pub/catalogue.txt, size_mb: 1, content: The catalogue. }
`
	for name, c := range map[string]struct{ from, to, want string }{
		"not a university":         {"type: UNIVERSITY", "type: CORPORATE", "only a university keeps transcripts"},
		"no student":               {"transcript: Nora Feld", "transcript: ' '", "a transcript names its student"},
		"a student twice":          {"transcript: Nora Feld", "transcript: ivo brandl", `"ivo brandl" has two transcripts`},
		"one mark":                 {"          - { name: cs340, value: B }\n", "", "a transcript needs at least two marks"},
		"not a mark":               {"{ name: cs340, value: B }", "{ name: cs340, value: E }", `mark cs340 is "E", not A, B, C, D or F`},
		"a lower case mark":        {"{ name: cs340, value: B }", "{ name: cs340, value: b }", `mark cs340 is "b", not A, B, C, D or F`},
		"a mark wanted":            {"{ name: cs340, value: B }", "{ name: cs340, value: B, wanted: [A] }", "mark cs340 wants a value; a contract asks for an average"},
		"no index":                 {"    transcript_index: /academic/records.db\n", "", "its transcripts need a transcript_index to list the students"},
		"an index not there":       {"transcript_index: /academic/records.db", "transcript_index: /academic/none.db", `file "/academic/none.db" is not on the server`},
		"a transcript index":       {"transcript_index: /academic/records.db", "transcript_index: /academic/transcripts/2047-0193.rec", "is a transcript itself"},
		"an index of nothing":      {"  - id: uni-cs", library + "  - id: uni-cs", "the server keeps no transcripts"},
		"a secret published daily": {"    transcript_index: /academic/records.db\n", "    transcript_index: /academic/records.db\n    daily:\n      - { path: '/pub/news-{date}.txt', size_mb: 1, sensitive: true, content: Today. }\n", "what is published under /pub is no secret, and cannot be sensitive"},
		"a secret published":       {"{ path: /academic/records.db, size_mb: 200000, sensitive: true, content: Student records. }", "{ path: /academic/records.db, size_mb: 2, content: Student records. }\n      - { path: /pub/secret.txt, size_mb: 1, sensitive: true, content: Not for anyone. }", "what is published under /pub is no secret, and cannot be sensitive"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(schooled(func(s string) string { return strings.Replace(s, c.from, c.to, 1) }))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// TestStaffMayBeWorkedOn: somebody may carry a personality and the weak
// points social engineering finds; somebody without is worked on by nobody.
func TestStaffMayBeWorkedOn(t *testing.T) {
	fsys := base()
	fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(staffed(`
      - { name: Ann Teller, role: cashier, home: /home/ateller, personality: cautious, weak: [trusts_it, talkative] }
      - { name: Bob Clerk, role: clerk, home: /home/bclerk }`))}
	w, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := w.ServerByID("central-bank")
	ann, _ := s.Person("Ann Teller")
	if ann.Personality != Cautious || !slices.Equal(ann.Weak, []string{"trusts_it", "talkative"}) {
		t.Errorf("Ann Teller loaded as %+v", ann)
	}
	if bob, _ := s.Person("Bob Clerk"); bob.Personality != "" || len(bob.Weak) != 0 {
		t.Errorf("Bob Clerk loaded as %+v", bob)
	}
	for _, w := range []string{"curious", "trusts_it", "overworked", "new", "talkative"} {
		if !WeakPoint(w) {
			t.Errorf("%s is no weak point", w)
		}
	}
	if WeakPoint("greedy") {
		t.Error("greedy is taken for a weak point")
	}
}

// TestStaffIsRefusedWhereItCannotBeWorkedOn: a personality is one of three,
// with one to three weak points of the five, none twice; weak points come
// with a personality.
func TestStaffIsRefusedWhereItCannotBeWorkedOn(t *testing.T) {
	ann := "{ name: Ann Teller, role: cashier, home: /home/ateller, personality: cautious, weak: [trusts_it, talkative] }"
	weak := "weak: [trusts_it, talkative]"
	for name, c := range map[string]struct{ from, to, want string }{
		"no such personality":       {"personality: cautious", "personality: careless", `personality "careless" is not gullible, cautious or paranoid`},
		"weak points alone":         {" personality: cautious,", "", "weak points need a personality"},
		"no weak point":             {weak, "weak: []", "somebody with a personality has one to three weak points"},
		"four weak points":          {weak, "weak: [trusts_it, talkative, new, curious]", "somebody with a personality has one to three weak points"},
		"no such weak point":        {weak, "weak: [greedy]", `weak point "greedy" is none of curious, trusts_it, overworked, new, talkative`},
		"the same weak point twice": {weak, "weak: [talkative, talkative]", `weak point "talkative" twice`},
	} {
		t.Run(name, func(t *testing.T) {
			fsys := base()
			fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(staffed("\n      - " + strings.Replace(ann, c.from, c.to, 1)))}
			_, err := Load(fsys)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// TestSensitiveDataIsAsBigAsItsBand: a sensitive file of data, a daily one
// too, is as big as the band of its server's security says, its ends
// included; a record with fields and a file nobody marked sensitive are small
// things, and are not held to it.
func TestSensitiveDataIsAsBigAsItsBand(t *testing.T) {
	practice := func(files string) fstest.MapFS {
		fsys := base()
		fsys["orgs/academy.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(string(fsys["orgs/academy.yaml"].Data),
			`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`,
			`      - { path: /readme.txt, size_mb: 1, content: "A practice machine." }`+"\n"+files, 1))}
		return fsys
	}
	data := func(size int) string {
		return fmt.Sprintf("      - { path: /data/books.db, size_mb: %d, sensitive: true, content: The books. }", size)
	}
	for _, size := range []int{50_000, 200_000} {
		if _, err := Load(practice(data(size))); err != nil {
			t.Errorf("%d MB of data on a server of security 1 is refused: %v", size, err)
		}
	}
	for _, size := range []int{49_999, 200_001} {
		if _, err := Load(practice(data(size))); err == nil ||
			!strings.Contains(err.Error(), fmt.Sprintf("test-1: /data/books.db is %d MB; sensitive data on a server of security 1 is 50000 to 200000 MB", size)) {
			t.Errorf("%d MB of data on a server of security 1: %v", size, err)
		}
	}
	small := `      - { path: /notes.txt, size_mb: 1, content: Notes. }
      - path: /people/ann.rec
        size_mb: 1
        sensitive: true
        content: Ann on file.
        fields:
          - { name: status, value: active }`
	if _, err := Load(practice(small)); err != nil {
		t.Errorf("small things are held to the band: %v", err)
	}
	if _, err := Load(func() fstest.MapFS {
		fsys := base()
		fsys["orgs/bank.yaml"] = &fstest.MapFile{Data: []byte(daily("/data/report-{date}.txt", 2))}
		return fsys
	}()); err == nil || !strings.Contains(err.Error(), "central-bank: /data/report-{date}.txt is 2 MB; sensitive data on a server of security 6 is 500000 to 2000000 MB") {
		t.Errorf("a daily file of data too small: %v", err)
	}
}
