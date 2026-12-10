// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

package world

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// The catalogue's addresses come only from ranges that are never routed on the
// public internet, so no fictional server is ever the address of a real host.
var reservedRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),      // RFC 1918
	netip.MustParsePrefix("172.16.0.0/12"),   // RFC 1918
	netip.MustParsePrefix("192.168.0.0/16"),  // RFC 1918
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598, shared address space
	netip.MustParsePrefix("192.0.2.0/24"),    // RFC 5737, TEST-NET-1
	netip.MustParsePrefix("198.51.100.0/24"), // RFC 5737, TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // RFC 5737, TEST-NET-3
	netip.MustParsePrefix("198.18.0.0/15"),   // RFC 2544, benchmarking
}

var idPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// logAction is what a line of a log says was done: a word in capitals, like the
// game's own CONNECT or READ.
var logAction = regexp.MustCompile(`^[A-Z]{2,16}$`)

// The files' YAML shapes. Unknown keys are an error, so a typo in a data file
// fails the start-up instead of silently dropping a value.

type worldFile struct {
	Epoch  time.Time `yaml:"epoch"`
	Police string    `yaml:"police"`
	Start  struct {
		Links    []string `yaml:"links"`
		Bank     string   `yaml:"bank"`
		Software []struct {
			ID      string `yaml:"id"`
			Version int    `yaml:"version"`
		} `yaml:"software"`
	} `yaml:"start"`
}

type orgFile struct {
	ID       string     `yaml:"id"`
	Name     string     `yaml:"name"`
	Type     ServerType `yaml:"type"`
	Faction  Faction    `yaml:"faction"`
	Location Point      `yaml:"location"`
	Servers  []struct {
		ID         string `yaml:"id"`
		Name       string `yaml:"name"`
		IP         string `yaml:"ip"`
		Security   int    `yaml:"security"`
		Proxy      bool   `yaml:"proxy"`
		Firewall   bool   `yaml:"firewall"`
		Monitor    bool   `yaml:"monitor"`
		Encryption bool   `yaml:"encryption"`
		Location   *Point `yaml:"location"`
		Files      []struct {
			Path      string `yaml:"path"`
			SizeMB    int    `yaml:"size_mb"`
			Encrypted bool   `yaml:"encrypted"`
			Sensitive bool   `yaml:"sensitive"`
			Content   string `yaml:"content"`
			Fields    []struct {
				Name   string   `yaml:"name"`
				Value  string   `yaml:"value"`
				Wanted []string `yaml:"wanted"`
			} `yaml:"fields"`
			Reveals    []string `yaml:"reveals"`
			Transcript *string  `yaml:"transcript"`
		} `yaml:"files"`
		Daily []struct {
			Path      string `yaml:"path"`
			SizeMB    int    `yaml:"size_mb"`
			Sensitive bool   `yaml:"sensitive"`
			Content   string `yaml:"content"`
		} `yaml:"daily"`
		Log []struct {
			When   string `yaml:"when"`
			Action string `yaml:"action"`
			From   string `yaml:"from"`
		} `yaml:"log"`
		People []struct {
			Name        string   `yaml:"name"`
			Role        string   `yaml:"role"`
			Home        string   `yaml:"home"`
			Personality string   `yaml:"personality"`
			Weak        []string `yaml:"weak"`
			Evidence    []struct {
				Name    string `yaml:"name"`
				SizeMB  int    `yaml:"size_mb"`
				Content string `yaml:"content"`
			} `yaml:"evidence"`
		} `yaml:"people"`
		Key *struct {
			Admin  string `yaml:"admin"`
			Holder string `yaml:"holder"`
			Path   string `yaml:"path"`
			Issuer string `yaml:"issuer"`
		} `yaml:"key"`
		Accounts *struct {
			File string `yaml:"file"`
			List []struct {
				Number  string `yaml:"number"`
				Holder  string `yaml:"holder"`
				Balance int64  `yaml:"balance"`
			} `yaml:"list"`
		} `yaml:"accounts"`
		Criminal        *criminalFile `yaml:"criminal"`
		TranscriptIndex string        `yaml:"transcript_index"`
	} `yaml:"servers"`
}

type softwareFile struct {
	Software []struct {
		ID          string `yaml:"id"`
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Versions    []struct {
			Version int    `yaml:"version"`
			Price   int    `yaml:"price"`
			SizeMB  int    `yaml:"size_mb"`
			CPUMHz  int    `yaml:"cpu_mhz"`
			RAMMB   int    `yaml:"ram_mb"`
			Reach   int    `yaml:"reach"`
			Gives   string `yaml:"gives"`
		} `yaml:"versions"`
	} `yaml:"software"`
}

// hardwareFile is hardware.yaml: the hardware the shop sells.
type hardwareFile struct {
	CPU []struct {
		MHz   int `yaml:"mhz"`
		Price int `yaml:"price"`
	} `yaml:"cpu"`
	RAM []struct {
		MB    int `yaml:"mb"`
		Price int `yaml:"price"`
	} `yaml:"ram"`
	// Disks are written in TB and modems in Gbps, the units they are sold
	// in; the game keeps them in MB and Mbps, as it keeps every size.
	Disk []struct {
		TB    int `yaml:"tb"`
		Price int `yaml:"price"`
	} `yaml:"disk"`
	Modem []struct {
		Gbps  int `yaml:"gbps"`
		Price int `yaml:"price"`
	} `yaml:"modem"`
	NIC []struct {
		Cards int `yaml:"cards"`
		Price int `yaml:"price"`
	} `yaml:"nic"`
}

// Load reads the catalogue from fsys: world.yaml, software.yaml, hardware.yaml
// where there is one, and one file per organisation under orgs/. It returns
// every problem it finds, not just the first.
func Load(fsys fs.FS) (*World, error) {
	v := &validator{}
	w := &World{
		serverByID:   map[string]*Server{},
		serverByIP:   map[netip.Addr]*Server{},
		softwareByID: map[string]*Software{},
	}

	orgPaths, err := fs.Glob(fsys, "orgs/*.yaml")
	if err != nil {
		return nil, err
	}
	if len(orgPaths) == 0 {
		v.add("orgs/: no organisation files")
	}
	sort.Strings(orgPaths)
	orgIDs := map[string]string{}
	for _, p := range orgPaths {
		var of orgFile
		if err := decode(fsys, p, &of); err != nil {
			v.add("%v", err)
			continue
		}
		v.org(w, orgIDs, p, &of)
	}

	v.references(w)
	v.sizes(w)

	var sf softwareFile
	if err := decode(fsys, "software.yaml", &sf); err != nil {
		v.add("%v", err)
	} else {
		v.software(w, &sf)
	}

	// A world without hardware.yaml sells no hardware.
	if _, err := fs.Stat(fsys, "hardware.yaml"); err == nil {
		var hf hardwareFile
		if err := decode(fsys, "hardware.yaml", &hf); err != nil {
			v.add("%v", err)
		} else {
			v.hardware(w, &hf)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		v.add("hardware.yaml: %v", err)
	}

	var wf worldFile
	if err := decode(fsys, "world.yaml", &wf); err != nil {
		v.add("%v", err)
	} else {
		v.start(w, &wf)
	}

	v.spacing(w)

	if err := v.err(); err != nil {
		return nil, err
	}

	sort.Slice(w.Orgs, func(i, j int) bool { return w.Orgs[i].ID < w.Orgs[j].ID })
	sort.Slice(w.Servers, func(i, j int) bool {
		if w.Servers[i].Name != w.Servers[j].Name {
			return w.Servers[i].Name < w.Servers[j].Name
		}
		return w.Servers[i].ID < w.Servers[j].ID
	})
	sort.Slice(w.Software, func(i, j int) bool { return w.Software[i].Name < w.Software[j].Name })
	return w, nil
}

func decode(fsys fs.FS, name string, out any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: more than one YAML document", name)
	}
	return nil
}

type validator struct {
	problems []string
	// keys and reveals name other servers, which may be in organisations
	// not loaded yet: they are resolved once every organisation is.
	keys    []pendingKey
	reveals []pendingReveal
	backups []pendingBackup
}

// pendingBackup is where a server's criminal records are backed up to, as
// the catalogue names it.
type pendingBackup struct {
	at     string
	server *Server
	backup string
}

// pendingKey is a server's key layer as the catalogue names it.
type pendingKey struct {
	at                          string
	server                      *Server
	admin, holder, path, issuer string
}

// pendingReveal is a file that names the servers reading it reveals.
type pendingReveal struct {
	at     string
	server *Server
	path   string
	ids    []string
}

func (v *validator) add(format string, args ...any) {
	v.problems = append(v.problems, fmt.Sprintf(format, args...))
}

func (v *validator) err() error {
	if len(v.problems) == 0 {
		return nil
	}
	return fmt.Errorf("world catalogue has %d problem(s):\n  %s", len(v.problems), strings.Join(v.problems, "\n  "))
}

func (v *validator) org(w *World, orgIDs map[string]string, file string, of *orgFile) {
	where := file
	if !idPattern.MatchString(of.ID) {
		v.add("%s: id %q must be lower-case letters, digits and single hyphens", where, of.ID)
	}
	if want := of.ID + ".yaml"; path.Base(file) != want {
		v.add("%s: the file of organisation %q must be named %s", where, of.ID, want)
	}
	if other, dup := orgIDs[of.ID]; dup {
		v.add("%s: organisation id %q is also used in %s", where, of.ID, other)
	}
	orgIDs[of.ID] = file
	if strings.TrimSpace(of.Name) == "" {
		v.add("%s: name is empty", where)
	}
	if !serverTypes[of.Type] {
		v.add("%s: unknown type %q", where, of.Type)
	}
	if !factions[of.Faction] {
		v.add("%s: unknown faction %q", where, of.Faction)
	}
	if of.Type.State() != (of.Faction == FactionGovernment) {
		v.add("%s: the state's own organisations, and nothing else, belong to the %s faction", where, FactionGovernment)
	}
	v.point(where, "location", of.Location)
	if len(of.Servers) == 0 {
		v.add("%s: an organisation needs at least one server", where)
	}

	org := &Org{ID: of.ID, Name: of.Name, Type: of.Type, Faction: of.Faction, Location: of.Location}
	for i, s := range of.Servers {
		at := fmt.Sprintf("%s: servers[%d]", where, i)
		if !idPattern.MatchString(s.ID) {
			v.add("%s: id %q must be lower-case letters, digits and single hyphens", at, s.ID)
		}
		if _, dup := w.serverByID[s.ID]; dup {
			v.add("%s: server id %q is used twice", at, s.ID)
		}
		ip, err := netip.ParseAddr(s.IP)
		switch {
		case err != nil || !ip.Is4():
			v.add("%s: ip %q is not an IPv4 address", at, s.IP)
		case !reserved(ip):
			v.add("%s: ip %s is a public internet address; the world uses reserved ranges only", at, ip)
		default:
			if other, dup := w.serverByIP[ip]; dup {
				v.add("%s: ip %s is also the address of %s", at, ip, other.ID)
			}
		}
		if s.Security < 1 || s.Security > 10 {
			v.add("%s: security %d must be from 1 to 10", at, s.Security)
		}
		name := s.Name
		if name == "" {
			name = of.Name
		}
		loc := of.Location
		if s.Location != nil {
			loc = *s.Location
			v.point(at, "location", loc)
		}
		srv := &Server{
			ID: s.ID, Name: name, IP: ip, Org: org, Security: s.Security,
			Proxy: s.Proxy, Firewall: s.Firewall, Monitor: s.Monitor, Encryption: s.Encryption, Location: loc,
		}
		// Encryption guards only the best-defended servers: its key is as long
		// as the server is strong, and the shortest is for security 7.
		if s.Encryption && (s.Security < MinEncrypted || org.Type.Public()) {
			v.add("%s: encryption is for servers of security %d and up that are not public", at, MinEncrypted)
		}
		paths := map[string]bool{}
		for j, f := range s.Files {
			fat := fmt.Sprintf("%s.files[%d]", at, j)
			if !strings.HasPrefix(f.Path, "/") || path.Clean(f.Path) != f.Path || f.Path == "/" {
				v.add("%s: path %q must be an absolute, clean file path", fat, f.Path)
			}
			if paths[f.Path] {
				v.add("%s: path %q appears twice on the server", fat, f.Path)
			}
			paths[f.Path] = true
			if f.SizeMB < 1 {
				v.add("%s: size_mb %d must be at least 1", fat, f.SizeMB)
			}
			if f.Sensitive && Published(f.Path) {
				v.add("%s: what is published under /pub is no secret, and cannot be sensitive", fat)
			}
			file := File{
				Path: f.Path, SizeMB: f.SizeMB, Encrypted: f.Encrypted,
				Sensitive: f.Sensitive, Content: f.Content,
			}
			if len(f.Fields) > 0 && f.Encrypted {
				v.add("%s: an encrypted file cannot be a record with fields", fat)
			}
			names := map[string]bool{}
			for k, fd := range f.Fields {
				dat := fmt.Sprintf("%s.fields[%d]", fat, k)
				if !FieldName(fd.Name) {
					v.add("%s: name %q must be lower case letters, digits and _", dat, fd.Name)
				}
				if names[fd.Name] {
					v.add("%s: name %q appears twice in the record", dat, fd.Name)
				}
				names[fd.Name] = true
				// A value a contract asks for has to be one `edit` takes.
				for _, value := range append([]string{fd.Value}, fd.Wanted...) {
					if !FieldValue(value) {
						v.add("%s: value %q cannot be typed into a field", dat, value)
					}
				}
				for _, w := range fd.Wanted {
					if w == fd.Value {
						v.add("%s: wanted value %q is the value the field holds already", dat, w)
					}
				}
				file.Fields = append(file.Fields, Field{Name: fd.Name, Value: fd.Value, Wanted: fd.Wanted})
			}
			if f.Transcript != nil {
				file.Transcript = v.transcript(fat, srv, file, *f.Transcript)
			}
			srv.Files = append(srv.Files, file)
			if len(f.Reveals) > 0 {
				v.reveals = append(v.reveals, pendingReveal{at: fat, server: srv, path: f.Path, ids: f.Reveals})
			}
		}
		sort.Slice(srv.Files, func(a, b int) bool { return srv.Files[a].Path < srv.Files[b].Path })
		v.transcriptIndex(at, srv, s.TranscriptIndex)
		if a := s.Accounts; a != nil {
			v.accounts(srv, at+".accounts", a.File, a.List)
		}
		if c := s.Criminal; c != nil {
			v.criminal(srv, at+".criminal", c)
		}
		if k := s.Key; k != nil {
			v.keys = append(v.keys, pendingKey{at: at + ".key", server: srv,
				admin: k.Admin, holder: k.Holder, path: k.Path, issuer: k.Issuer})
		}
		for j, d := range s.Daily {
			dat := fmt.Sprintf("%s.daily[%d]", at, j)
			if !strings.Contains(d.Path, DateMark) {
				v.add("%s: path %q must name its day with %s", dat, d.Path, DateMark)
			}
			if day := strings.ReplaceAll(d.Path, DateMark, "2049-01-01"); !strings.HasPrefix(day, "/") || path.Clean(day) != day {
				v.add("%s: path %q must be an absolute, clean file path", dat, d.Path)
			}
			if paths[d.Path] {
				v.add("%s: path %q appears twice on the server", dat, d.Path)
			}
			paths[d.Path] = true
			if d.SizeMB < 1 {
				v.add("%s: size_mb %d must be at least 1", dat, d.SizeMB)
			}
			if d.Sensitive && Published(d.Path) {
				v.add("%s: what is published under /pub is no secret, and cannot be sensitive", dat)
			}
			srv.Daily = append(srv.Daily, DailyFile{Path: d.Path, SizeMB: d.SizeMB, Sensitive: d.Sensitive, Content: d.Content})
		}
		// A line somebody else left is known by when it was written, to the
		// second: what a run's LogEditor made of it stays with it however the
		// lines around it change.
		written := map[int64]bool{}
		for j, l := range s.Log {
			lat := fmt.Sprintf("%s.log[%d]", at, j)
			when, err := time.Parse(time.RFC3339, l.When)
			if err != nil || when.Nanosecond() != 0 {
				v.add("%s: when %q must be a time like 2048-12-28T03:12:00Z", lat, l.When)
			} else if written[when.Unix()] {
				v.add("%s: when %q is the time of another line in the server's log", lat, l.When)
			}
			written[when.Unix()] = true
			if !logAction.MatchString(l.Action) {
				v.add("%s: action %q must be a word in capitals", lat, l.Action)
			}
			from, err := netip.ParseAddr(l.From)
			switch {
			case err != nil || !from.Is4():
				v.add("%s: from %q must be an IPv4 address", lat, l.From)
			case !reserved(from):
				v.add("%s: from %s is a public internet address; the world uses reserved ranges only", lat, from)
			case from == srv.IP:
				v.add("%s: from %q is the server's own address", lat, l.From)
			}
			srv.Log = append(srv.Log, LogLine{When: when, Action: l.Action, From: from})
		}
		// Nobody is framed on a public service, where anybody may read what is
		// there, or on the practice machine, which nobody looks into.
		if len(s.People) > 0 && (org.Type.Public() || org.Type == TypeDarkNodeTest) {
			v.add("%s: a %s server has no people to frame", at, org.Type)
		}
		names, evidence := map[string]bool{}, map[string]bool{}
		for j, pp := range s.People {
			pat := fmt.Sprintf("%s.people[%d]", at, j)
			if !FieldValue(pp.Name) {
				v.add("%s: name %q cannot be typed", pat, pp.Name)
			}
			if names[pp.Name] {
				v.add("%s: name %q appears twice on the server", pat, pp.Name)
			}
			names[pp.Name] = true
			if pp.Role == "" {
				v.add("%s: role is missing", pat)
			}
			if !strings.HasPrefix(pp.Home, "/") || path.Clean(pp.Home) != pp.Home || pp.Home == "/" {
				v.add("%s: home %q must be an absolute, clean directory", pat, pp.Home)
			}
			person := Person{Name: pp.Name, Role: pp.Role, Home: pp.Home, Personality: pp.Personality, Weak: pp.Weak}
			v.socially(pat, pp.Personality, pp.Weak)
			// A home is found by what is in it, so it has to hold something.
			if !slices.ContainsFunc(srv.Files, func(f File) bool { return person.Holds(f.Path) }) {
				v.add("%s: home %s holds none of the server's files", pat, pp.Home)
			}
			for _, other := range srv.People {
				if other.Holds(pp.Home) || person.Holds(other.Home) || other.Home == pp.Home {
					v.add("%s: home %s is inside %s's or holds it", pat, pp.Home, other.Name)
				}
			}
			for k, e := range pp.Evidence {
				eat := fmt.Sprintf("%s.evidence[%d]", pat, k)
				// `plant <name>` finds a piece by its name alone.
				if !EvidenceName(e.Name) {
					v.add("%s: name %q must be a file name of lower case letters, digits, . _ and -", eat, e.Name)
				}
				if evidence[e.Name] {
					v.add("%s: name %q is the name of other evidence on the server", eat, e.Name)
				}
				evidence[e.Name] = true
				if e.SizeMB < 1 {
					v.add("%s: size_mb %d must be at least 1", eat, e.SizeMB)
				}
				if strings.TrimSpace(e.Content) == "" {
					v.add("%s: content is missing", eat)
				}
				person.Evidence = append(person.Evidence, Evidence{Name: e.Name, SizeMB: e.SizeMB, Content: e.Content})
			}
			srv.People = append(srv.People, person)
		}
		org.Servers = append(org.Servers, srv)
		w.Servers = append(w.Servers, srv)
		if s.ID != "" {
			w.serverByID[s.ID] = srv
		}
		if ip.IsValid() {
			w.serverByIP[ip] = srv
		}
	}
	w.Orgs = append(w.Orgs, org)
}

// MinSpacing is how far apart, at least, two servers stand on the world map,
// in the map's units. Closer than that their dots run into each other, and so
// does what a click on one of them picks.
const MinSpacing = 6.0

// spacing keeps every two servers at least MinSpacing apart on the map. A
// server with no place of its own stands where its organisation does, so an
// organisation of several servers places each of them.
// accountNumber is how an account of a bank is written: four digits, a
// hyphen and four more.
var accountNumber = regexp.MustCompile(`^[0-9]{4}-[0-9]{4}$`)

// accounts checks the accounts a bank's server holds: only a bank holds any,
// a file of the server's lists them, and each has a number of its own, a
// holder and something in it.
func (v *validator) accounts(srv *Server, at, file string, list []struct {
	Number  string `yaml:"number"`
	Holder  string `yaml:"holder"`
	Balance int64  `yaml:"balance"`
}) {
	if srv.Org.Type != TypeBank {
		v.add("%s: only a bank holds accounts", at)
	}
	if !slices.ContainsFunc(srv.Files, func(f File) bool { return f.Path == file }) {
		v.add("%s: file %q is not on the server", at, file)
	}
	if len(list) == 0 {
		v.add("%s: no accounts", at)
	}
	out := &Accounts{File: file}
	numbers := map[string]bool{}
	for j, a := range list {
		aat := fmt.Sprintf("%s.list[%d]", at, j)
		if !accountNumber.MatchString(a.Number) {
			v.add("%s: number %q must be four digits, a hyphen and four more", aat, a.Number)
		}
		if numbers[a.Number] {
			v.add("%s: number %q appears twice", aat, a.Number)
		}
		numbers[a.Number] = true
		if strings.TrimSpace(a.Holder) == "" {
			v.add("%s: holder is empty", aat)
		}
		if a.Balance < 1 {
			v.add("%s: balance %d must be at least 1", aat, a.Balance)
		}
		out.List = append(out.List, Account{Number: a.Number, Holder: a.Holder, Balance: a.Balance})
	}
	srv.Accounts = out
}

// transcript checks a file that is a student's transcript, and returns the
// student: only a university keeps transcripts, each names a student of its
// own on the server, and its fields are at least two marks, which no
// contract asks for by value — a contract asks for an average.
func (v *validator) transcript(at string, srv *Server, f File, student string) string {
	student = strings.TrimSpace(student)
	if srv.Org.Type != TypeUniversity {
		v.add("%s: only a university keeps transcripts", at)
	}
	if student == "" {
		v.add("%s: a transcript names its student", at)
	}
	for _, other := range srv.Files {
		if other.Transcript != "" && strings.EqualFold(other.Transcript, student) {
			v.add("%s: %q has two transcripts", at, student)
		}
	}
	if len(f.Fields) < 2 {
		v.add("%s: a transcript needs at least two marks", at)
	}
	for _, field := range f.Fields {
		if _, ok := MarkPoints(field.Value); !ok {
			v.add("%s: mark %s is %q, not A, B, C, D or F", at, field.Name, field.Value)
		}
		if len(field.Wanted) > 0 {
			v.add("%s: mark %s wants a value; a contract asks for an average", at, field.Name)
		}
	}
	return student
}

// transcriptIndex checks where a server lists the students whose
// transcripts it keeps: a file of its own that is no transcript, on a server
// that keeps some; and that a server keeping transcripts lists them.
func (v *validator) transcriptIndex(at string, srv *Server, index string) {
	kept := slices.ContainsFunc(srv.Files, func(f File) bool { return f.Transcript != "" })
	switch f, listed := fileOn(srv, index); {
	case index == "" && kept:
		v.add("%s: its transcripts need a transcript_index to list the students", at)
	case index == "":
	case !listed:
		v.add("%s.transcript_index: file %q is not on the server", at, index)
	case f.Transcript != "":
		v.add("%s.transcript_index: %q is a transcript itself", at, index)
	case !kept:
		v.add("%s.transcript_index: the server keeps no transcripts", at)
	default:
		srv.TranscriptIndex = index
	}
}

// fileOn returns the file at a path on a server.
func fileOn(srv *Server, path string) (File, bool) {
	for _, f := range srv.Files {
		if f.Path == path {
			return f, true
		}
	}
	return File{}, false
}

// socially checks how somebody may be worked on for the password: a
// personality of the three, with one to three weak points of the five, none
// twice; or neither, for somebody nobody works on.
func (v *validator) socially(at, personality string, weak []string) {
	switch personality {
	case "":
		if len(weak) > 0 {
			v.add("%s: weak points need a personality", at)
		}
		return
	case Gullible, Cautious, Paranoid:
	default:
		v.add("%s: personality %q is not gullible, cautious or paranoid", at, personality)
	}
	if len(weak) < 1 || len(weak) > 3 {
		v.add("%s: somebody with a personality has one to three weak points", at)
	}
	for i, w := range weak {
		if !WeakPoint(w) {
			v.add("%s: weak point %q is none of %s", at, w, strings.Join(weakPoints, ", "))
		}
		if slices.Contains(weak[:i], w) {
			v.add("%s: weak point %q twice", at, w)
		}
	}
}

// criminalFile is a server's criminal records as the catalogue writes them.
type criminalFile struct {
	File   string `yaml:"file"`
	Backup struct {
		Server string `yaml:"server"`
		File   string `yaml:"file"`
	} `yaml:"backup"`
	List []struct {
		Person  string   `yaml:"person"`
		Entries []string `yaml:"entries"`
	} `yaml:"list"`
}

// criminal checks the criminal records a server keeps: only a criminal
// database keeps any, a file of the server's lists them, and each names a
// person of its own with something they were convicted of. Where they are
// backed up is resolved with the other references.
func (v *validator) criminal(srv *Server, at string, c *criminalFile) {
	if srv.Org.Type != TypeCriminalDatabase {
		v.add("%s: only a criminal database keeps criminal records", at)
	}
	if !slices.ContainsFunc(srv.Files, func(f File) bool { return f.Path == c.File }) {
		v.add("%s: file %q is not on the server", at, c.File)
	}
	if len(c.List) == 0 {
		v.add("%s: no records", at)
	}
	out := &Criminal{File: c.File, BackupFile: c.Backup.File}
	people := map[string]bool{}
	for j, r := range c.List {
		rat := fmt.Sprintf("%s.list[%d]", at, j)
		name := strings.ToLower(strings.TrimSpace(r.Person))
		if name == "" {
			v.add("%s: person is empty", rat)
		}
		if people[name] {
			v.add("%s: %q has two records", rat, r.Person)
		}
		people[name] = true
		if len(r.Entries) == 0 || slices.ContainsFunc(r.Entries, func(e string) bool { return strings.TrimSpace(e) == "" }) {
			v.add("%s: a record needs entries, none of them empty", rat)
		}
		out.List = append(out.List, Conviction{Person: r.Person, Entries: r.Entries})
	}
	srv.Criminal = out
	v.backups = append(v.backups, pendingBackup{at: at + ".backup", server: srv, backup: c.Backup.Server})
}

// sizes checks that every sensitive file of data, the daily ones included, is
// as big as its server's band says. A key and a record with fields — a
// transcript is one, its marks its fields — are small things whatever they
// guard, and so is anything not marked sensitive.
func (v *validator) sizes(w *World) {
	keys := map[string]bool{}
	for _, s := range w.Servers {
		if s.Key != nil {
			keys[s.Key.Holder.ID+"\x00"+s.Key.Path] = true
		}
	}
	check := func(s *Server, path string, size int) {
		if smallest, largest := DataBand(s.Security); size < smallest || size > largest {
			v.add("%s: %s is %d MB; sensitive data on a server of security %d is %d to %d MB",
				s.ID, path, size, s.Security, smallest, largest)
		}
	}
	for _, s := range w.Servers {
		for _, f := range s.Files {
			if f.Sensitive && len(f.Fields) == 0 && !keys[s.ID+"\x00"+f.Path] {
				check(s, f.Path, f.SizeMB)
			}
		}
		for _, d := range s.Daily {
			if d.Sensitive {
				check(s, d.Path, d.SizeMB)
			}
		}
	}
}

// references resolves what the servers' key layers and files name, once every
// organisation is loaded.
func (v *validator) references(w *World) {
	for _, b := range v.backups {
		s, ok := w.serverByID[b.backup]
		switch {
		case !ok:
			v.add("%s: server %q is no server", b.at, b.backup)
		case s == b.server:
			v.add("%s: the records cannot be backed up to the server that keeps them", b.at)
		case s.Org != b.server.Org:
			v.add("%s: %s is not a server of the same organisation", b.at, b.backup)
		case !slices.ContainsFunc(s.Files, func(f File) bool { return f.Path == b.server.Criminal.BackupFile }):
			v.add("%s: %s keeps no file at %q", b.at, b.backup, b.server.Criminal.BackupFile)
		case s.Criminal != nil:
			v.add("%s: %s keeps criminal records of its own", b.at, b.backup)
		case s.BacksUp != nil:
			v.add("%s: %s backs up another server's records already", b.at, b.backup)
		default:
			b.server.Criminal.Backup, s.BacksUp = s, b.server
		}
	}
	for _, r := range v.reveals {
		var revealed []*Server
		for _, id := range r.ids {
			s, ok := w.serverByID[id]
			switch {
			case !ok:
				v.add("%s: reveals unknown server %q", r.at, id)
			case s == r.server:
				v.add("%s: reveals the server it is on", r.at)
			default:
				revealed = append(revealed, s)
			}
		}
		for i := range r.server.Files {
			if r.server.Files[i].Path == r.path {
				r.server.Files[i].Reveals = revealed
			}
		}
	}
	for _, k := range v.keys {
		if strings.TrimSpace(k.admin) == "" {
			v.add("%s: admin is empty", k.at)
		}
		holder, ok := w.serverByID[k.holder]
		switch {
		case !ok:
			v.add("%s: holder %q is no server", k.at, k.holder)
		case holder == k.server:
			v.add("%s: the key cannot be kept on the server it opens", k.at)
		case !slices.ContainsFunc(holder.Files, func(f File) bool { return f.Path == k.path }):
			v.add("%s: %s keeps no file at %q", k.at, k.holder, k.path)
		}
		issuer, ok := w.serverByID[k.issuer]
		switch {
		case !ok:
			v.add("%s: issuer %q is no server", k.at, k.issuer)
		case issuer.Org != k.server.Org || issuer.Security >= k.server.Security:
			v.add("%s: issuer %q must be a weaker machine of the same organisation", k.at, k.issuer)
		case holder != nil && !slices.ContainsFunc(issuer.Files, func(f File) bool { return slices.Contains(f.Reveals, holder) }):
			v.add("%s: nothing on %s reveals %s, where the key is kept", k.at, k.issuer, k.holder)
		}
		if holder != nil && issuer != nil {
			k.server.Key = &Key{Admin: k.admin, Holder: holder, Path: k.path, Issuer: issuer}
		}
	}
}

func (v *validator) spacing(w *World) {
	for i, a := range w.Servers {
		for _, b := range w.Servers[i+1:] {
			if d := math.Hypot(a.Location.X-b.Location.X, a.Location.Y-b.Location.Y); d < MinSpacing {
				v.add("servers %s and %s stand %.1f apart on the map; keep them at least %g apart",
					a.ID, b.ID, d, MinSpacing)
			}
		}
	}
}

func (v *validator) point(where, field string, p Point) {
	if p.X < 0 || p.X > 100 || p.Y < 0 || p.Y > 100 {
		v.add("%s: %s (%g, %g) must lie within 0..100", where, field, p.X, p.Y)
	}
}

func (v *validator) software(w *World, sf *softwareFile) {
	if len(sf.Software) == 0 {
		v.add("software.yaml: no software")
	}
	for i, s := range sf.Software {
		at := fmt.Sprintf("software.yaml: software[%d]", i)
		if !regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`).MatchString(s.ID) {
			v.add("%s: id %q must be lower-case letters, digits and single underscores", at, s.ID)
		}
		// The terminal reads `run new` as "start a run" and `run <id>` as
		// "set this program to work", so a program called "new" would make
		// one of the two unreachable.
		if s.ID == "new" {
			v.add("%s: a program cannot be called %q: the terminal keeps that word for `run new`", at, s.ID)
		}
		if _, dup := w.softwareByID[s.ID]; dup {
			v.add("%s: id %q is used twice", at, s.ID)
		}
		if strings.TrimSpace(s.Name) == "" {
			v.add("%s: name is empty", at)
		}
		if len(s.Versions) == 0 {
			v.add("%s: no versions", at)
		}
		sw := &Software{ID: s.ID, Name: s.Name, Description: s.Description}
		for j, sv := range s.Versions {
			vat := fmt.Sprintf("%s.versions[%d]", at, j)
			if sv.Version != j+1 {
				v.add("%s: version %d must be %d (versions run 1, 2, 3 in order)", vat, sv.Version, j+1)
			}
			if sv.Price < 0 || sv.SizeMB < 1 || sv.CPUMHz < 0 || sv.RAMMB < 0 {
				v.add("%s: price, cpu_mhz and ram_mb must not be negative and size_mb must be at least 1", vat)
			}
			// A reach of nothing is every server; a later version never
			// reaches less far than the one before it.
			if sv.Reach < 0 || sv.Reach > 10 {
				v.add("%s: reach %d must be from 1 to 10, or left out for every server", vat, sv.Reach)
			}
			if j > 0 {
				before := s.Versions[j-1].Reach
				if (before == 0 && sv.Reach != 0) || (before > 0 && sv.Reach != 0 && sv.Reach <= before) {
					v.add("%s: reaches no further than the version before it", vat)
				}
				// The shop says what a newer version is for: how far it
				// reaches, or else what it gives.
				if before == 0 && sv.Reach == 0 && strings.TrimSpace(sv.Gives) == "" {
					v.add("%s: reaches as far as the version before it, so it must say what it gives", vat)
				}
			}
			if len(sv.Gives) > 60 || strings.ContainsAny(sv.Gives, "\n\r") {
				v.add("%s: gives must be one line of at most 60 characters", vat)
			}
			sw.Versions = append(sw.Versions, SoftwareVersion{
				Version: sv.Version, Price: sv.Price, SizeMB: sv.SizeMB, CPUMHz: sv.CPUMHz, RAMMB: sv.RAMMB,
				Reach: sv.Reach, Gives: sv.Gives,
			})
		}
		w.Software = append(w.Software, sw)
		w.softwareByID[s.ID] = sw
	}
}

func (v *validator) hardware(w *World, hf *hardwareFile) {
	for _, c := range hf.CPU {
		w.CPUs = append(w.CPUs, Part{Size: c.MHz, Price: c.Price})
	}
	for _, r := range hf.RAM {
		w.RAM = append(w.RAM, Part{Size: r.MB, Price: r.Price})
	}
	for _, d := range hf.Disk {
		w.Disks = append(w.Disks, Part{Size: d.TB * MBPerTB, Price: d.Price})
	}
	for _, m := range hf.Modem {
		w.Modems = append(w.Modems, Part{Size: m.Gbps * MbpsPerGbps, Price: m.Price})
	}
	for _, n := range hf.NIC {
		w.NICs = append(w.NICs, Part{Size: n.Cards, Price: n.Price})
	}
	v.parts("cpu", "MHz", w.CPUs)
	v.parts("ram", "MB", w.RAM)
	v.parts("disk", "MB", w.Disks)
	v.parts("modem", "Mbps", w.Modems)
	v.parts("nic", "cards", w.NICs)
}

// parts checks one list of hardware: every model costs something, and each is
// bigger than the one before it, so that "the next one up" is never unclear.
func (v *validator) parts(list, unit string, parts []Part) {
	for i, p := range parts {
		at := fmt.Sprintf("hardware.yaml: %s[%d]", list, i)
		if p.Size <= 0 || p.Price <= 0 {
			v.add("%s: size and price must both be more than nothing", at)
		}
		if i > 0 && p.Size <= parts[i-1].Size {
			v.add("%s: %d %s must be more than the %d %s before it", at, p.Size, unit, parts[i-1].Size, unit)
		}
	}
}

func (v *validator) start(w *World, wf *worldFile) {
	if wf.Epoch.IsZero() {
		v.add("world.yaml: epoch is required")
	}
	w.Epoch = wf.Epoch.UTC()
	seen := map[string]bool{}
	for _, id := range wf.Start.Links {
		s, ok := w.serverByID[id]
		if !ok {
			v.add("world.yaml: start.links names unknown server %q", id)
			continue
		}
		if seen[id] {
			v.add("world.yaml: start.links names %q twice", id)
			continue
		}
		seen[id] = true
		w.Start.Links = append(w.Start.Links, s)
	}
	bank, ok := w.serverByID[wf.Start.Bank]
	switch {
	case !ok:
		v.add("world.yaml: start.bank names unknown server %q", wf.Start.Bank)
	case bank.Type() != TypeBank:
		v.add("world.yaml: start.bank %q is not a bank", wf.Start.Bank)
	case !seen[bank.ID]:
		v.add("world.yaml: start.bank %q must also be in start.links", wf.Start.Bank)
	default:
		w.Start.Bank = bank
	}
	if wf.Police != "" {
		s, ok := w.serverByID[wf.Police]
		switch {
		case !ok:
			v.add("world.yaml: police names unknown server %q", wf.Police)
		case s.Criminal == nil:
			v.add("world.yaml: police %q keeps no criminal records", wf.Police)
		default:
			w.Police = s
		}
	}
	for _, ref := range wf.Start.Software {
		sw, ok := w.softwareByID[ref.ID]
		if !ok {
			v.add("world.yaml: start.software names unknown program %q", ref.ID)
			continue
		}
		if _, ok := sw.Version(ref.Version); !ok {
			v.add("world.yaml: program %q has no version %d", ref.ID, ref.Version)
			continue
		}
		w.Start.Software = append(w.Start.Software, SoftwareRef{ID: ref.ID, Version: ref.Version})
	}
}

func reserved(ip netip.Addr) bool {
	for _, p := range reservedRanges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
