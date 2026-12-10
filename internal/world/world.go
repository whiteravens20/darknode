// Copyright (C) 2026 White Ravens. AGPL-3.0-only with an additional term; see LICENSE and NOTICE.

// Package world holds the world catalogue: the organisations, servers, files,
// people and software that every player shares. The catalogue is read once at
// start-up from data files and never changes while the server runs; what a
// player does to the world is stored per run, beside it.
package world

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ServerType is the kind of organisation a server belongs to.
type ServerType string

// The server types of the catalogue.
const (
	TypeInterNIC         ServerType = "INTERNIC"
	TypeNews             ServerType = "NEWS"
	TypeISP              ServerType = "ISP"
	TypeUniversity       ServerType = "UNIVERSITY"
	TypeCorporate        ServerType = "CORPORATE"
	TypeBank             ServerType = "BANK"
	TypeStockMarket      ServerType = "STOCK_MARKET"
	TypeGovernment       ServerType = "GOVERNMENT"
	TypeSocialSecurity   ServerType = "SOCIAL_SECURITY"
	TypeCriminalDatabase ServerType = "CRIMINAL_DATABASE"
	TypeDarkNodeTest     ServerType = "DARKNODE_TEST"
	TypeDarkNodeInternal ServerType = "DARKNODE_INTERNAL"
	TypeLANHost          ServerType = "LAN_HOST"
)

var serverTypes = map[ServerType]bool{
	TypeInterNIC: true, TypeNews: true, TypeISP: true, TypeUniversity: true,
	TypeCorporate: true, TypeBank: true, TypeStockMarket: true, TypeGovernment: true,
	TypeSocialSecurity: true, TypeCriminalDatabase: true, TypeDarkNodeTest: true,
	TypeDarkNodeInternal: true, TypeLANHost: true,
}

// Public reports whether a plain connection to a server of this type starts
// no trace: InterNIC and the news servers are there to be read.
func (t ServerType) Public() bool {
	return t == TypeInterNIC || t == TypeNews
}

// State reports whether this kind of organisation is the state's own: a
// government office, the social insurance, or a criminal database. Every one
// of them belongs to the government's faction, and nothing else does.
func (t ServerType) State() bool {
	return t == TypeGovernment || t == TypeSocialSecurity || t == TypeCriminalDatabase
}

// Faction is one of the four factions an organisation can belong to.
type Faction string

// The factions.
const (
	FactionNone        Faction = ""
	FactionCorporate   Faction = "CORPORATE"
	FactionGovernment  Faction = "GOVERNMENT"
	FactionUnderground Faction = "UNDERGROUND"
	FactionAcademic    Faction = "ACADEMIC"
)

var factions = map[Faction]bool{
	FactionNone: true, FactionCorporate: true, FactionGovernment: true,
	FactionUnderground: true, FactionAcademic: true,
}

// Point is a position on the world map, each coordinate from 0 to 100.
type Point struct {
	X float64 `yaml:"x"`
	Y float64 `yaml:"y"`
}

// File is a file on a server.
type File struct {
	Path      string
	SizeMB    int
	Encrypted bool
	Sensitive bool
	Content   string
	// Fields are the record's fields, for a file that is a record: what
	// `cat` shows after its content, and what `edit` changes.
	Fields []Field
	// Transcript is the student whose transcript the file is, empty for any
	// other file: its fields are their marks, one for each course, and the
	// average of the marks is worked out from them.
	Transcript string
	// Reveals are the servers whose addresses reading the file gives.
	Reveals []*Server
}

// Field is one field of a record: its name, the value it holds, and the
// values a contract may ask to have written into it.
type Field struct {
	Name   string
	Value  string
	Wanted []string
}

// Published reports whether a file is one its server publishes, under /pub:
// open to anybody connected, root or not, and no secret.
func Published(path string) bool { return strings.HasPrefix(path, "/pub/") }

// marks are the marks a transcript gives, and what each counts for in the
// average of the marks.
var marks = map[string]int{"A": 4, "B": 3, "C": 2, "D": 1, "F": 0}

// MarkPoints is what a mark counts for in an average, and whether it is a
// mark at all.
func MarkPoints(mark string) (int, bool) {
	p, ok := marks[mark]
	return p, ok
}

// Field returns the record's field of that name.
func (f File) Field(name string) (Field, bool) {
	for _, field := range f.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return Field{}, false
}

var (
	fieldName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)
	fieldValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .,'&/-]{0,47}$`)
)

// FieldName reports whether a name can be a field's: short, lower case, no
// spaces, so it can be typed as it stands.
func FieldName(s string) bool { return fieldName.MatchString(s) }

// FieldValue reports whether a value can stand in a field: one line of
// letters, digits, spaces and a little punctuation, never a quote or a
// backslash, so that `edit` can be given any value a contract asks for.
func FieldValue(s string) bool { return fieldValue.MatchString(s) }

// Person is somebody who works at a server's organisation and keeps files of
// their own on it, in their home directory. A contract may want them framed:
// evidence the client sends, planted among their files.
type Person struct {
	Name string
	Role string
	// Home is the directory their own files are in.
	Home string
	// Evidence is what a client may send to frame them, one piece to a
	// contract. Somebody with none is only somebody else's colleague.
	Evidence []Evidence
	// Personality is how they take to being worked on for the password —
	// Gullible, Cautious or Paranoid — and Weak what they fall for; empty
	// for somebody nobody can work on.
	Personality string
	Weak        []string
}

// The personalities somebody may be worked on with.
const (
	Gullible = "gullible"
	Cautious = "cautious"
	Paranoid = "paranoid"
)

// weakPoints are what somebody may fall for: opening what is sent, a call
// from the helpdesk, reading nothing twice, not knowing who is who yet, and
// telling strangers too much.
var weakPoints = []string{"curious", "trusts_it", "overworked", "new", "talkative"}

// WeakPoint reports whether a name is one of the weak points somebody may
// have.
func WeakPoint(name string) bool { return slices.Contains(weakPoints, name) }

// WeakPoints are all the weak points somebody may have, in their order.
func WeakPoints() []string { return slices.Clone(weakPoints) }

// Holds reports whether a path is among the person's own files.
func (p Person) Holds(path string) bool { return strings.HasPrefix(path, p.Home+"/") }

// Evidence is a file a client sends to frame somebody.
type Evidence struct {
	Name    string
	SizeMB  int
	Content string
}

var evidenceName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)

// EvidenceName reports whether a name can be a piece of evidence's: a file
// name that can be typed as it stands.
func EvidenceName(s string) bool { return evidenceName.MatchString(s) }

// Server is a machine a player can connect to.
type Server struct {
	ID       string
	Name     string
	IP       netip.Addr
	Org      *Org
	Security int
	Proxy    bool
	Firewall bool
	Monitor  bool
	// Encryption is an encrypted login before every other layer, on the
	// best-defended servers: its key is as long as the server is strong.
	Encryption bool
	Location   Point
	Files      []File
	// Daily are the files the server's owner writes every day of the game's
	// clock.
	Daily []DailyFile
	// Log are the lines somebody else left in the server's log before any
	// run came: the same for every run.
	Log []LogLine
	// People are the people who keep files of their own on the server.
	People []Person
	// Key, when set, is a private key layer after the password: root needs
	// the administrator's key loaded as well.
	Key *Key
	// Accounts, on a bank's server, are the accounts it holds for people.
	Accounts *Accounts
	// Criminal, on a criminal database's server, are the criminal records it
	// keeps; BacksUp, on the server they are backed up to, is the server
	// whose records it keeps a copy of.
	Criminal *Criminal
	BacksUp  *Server
	// TranscriptIndex, on a university's server that keeps transcripts, is
	// the file that lists the students whose transcripts they are; empty
	// anywhere else.
	TranscriptIndex string
}

// Criminal are the criminal records a server keeps: the file of the
// server's that lists them, the server and the file there that a copy of
// them is backed up to, which puts them back a day after a change, and the
// records.
type Criminal struct {
	File       string
	Backup     *Server
	BackupFile string
	List       []Conviction
}

// Conviction is somebody's criminal record: what they were convicted of,
// one entry for each.
type Conviction struct {
	Person  string
	Entries []string
}

// Record is a person's record among the ones kept, found by the name as it
// is written in any case.
func (c *Criminal) Record(person string) (Conviction, bool) {
	for _, r := range c.List {
		if strings.EqualFold(r.Person, person) {
			return r, true
		}
	}
	return Conviction{}, false
}

// Accounts are the accounts a bank's server holds: the file of the server's
// that lists them, and the accounts.
type Accounts struct {
	File string
	List []Account
}

// Account is an account a bank holds for somebody, and what it holds at the
// start of each day of the game's clock: wages and deposits fill it again.
type Account struct {
	Number  string
	Holder  string
	Balance int64
}

// Account returns the account of that number, if the bank holds it.
func (a *Accounts) Account(number string) (Account, bool) {
	for _, acct := range a.List {
		if acct.Number == number {
			return acct, true
		}
	}
	return Account{}, false
}

// MinEncrypted is the least security a server with an encrypted login has.
const MinEncrypted = 7

// Key is a server's private key layer. Root there needs the key loaded after
// the password, and no program breaks it: the key is a file on the
// administrator's own machine, and the layer names the machine of the same
// organisation where the hunt for it starts.
type Key struct {
	// Admin is the administrator whose key it is, as a contract names them.
	Admin string
	// Holder is the machine the key file is kept on, and Path where.
	Holder *Server
	Path   string
	// Issuer is the machine the layer names when the key is missing: one of
	// the organisation's, weaker than the server, with a file that reveals
	// the holder.
	Issuer *Server
}

// DailyFile is a file a server's owner writes every day of the game's clock,
// the same for every player: its path and its content name the day where
// they say DateMark.
type DailyFile struct {
	Path      string
	SizeMB    int
	Sensitive bool
	Content   string
}

// LogLine is a line somebody else left in a server's log: when, what they
// did, and the address they came from. When is to the second and no other
// line of the server's shares it, so it names the line.
type LogLine struct {
	When   time.Time
	Action string
	From   netip.Addr
}

// DateMark is where a daily file's path and content name its day.
const DateMark = "{date}"

// On is the file the owner writes on a day of the game's clock.
func (d DailyFile) On(day time.Time) File {
	date := day.Format("2006-01-02")
	return File{
		Path: strings.ReplaceAll(d.Path, DateMark, date), SizeMB: d.SizeMB,
		Sensitive: d.Sensitive, Content: strings.ReplaceAll(d.Content, DateMark, date),
	}
}

// Person returns the person of that name on the server.
func (s *Server) Person(name string) (Person, bool) {
	for _, p := range s.People {
		if p.Name == name {
			return p, true
		}
	}
	return Person{}, false
}

// TranscriptOf returns the student's transcript on the server, by name in
// any case.
func (s *Server) TranscriptOf(student string) (File, bool) {
	for _, f := range s.Files {
		if f.Transcript != "" && strings.EqualFold(f.Transcript, student) {
			return f, true
		}
	}
	return File{}, false
}

// Type is the type of the server's organisation.
func (s *Server) Type() ServerType { return s.Org.Type }

// Org is an organisation of the world.
type Org struct {
	ID       string
	Name     string
	Type     ServerType
	Faction  Faction
	Location Point
	Servers  []*Server
}

// SoftwareVersion is one purchasable version of a program.
type SoftwareVersion struct {
	Version int
	Price   int
	SizeMB  int
	CPUMHz  int
	RAMMB   int
	// Reach is the best-defended server the version works on, by its
	// security level; 0 is every server.
	Reach int
	// Gives is what the version does that sets it apart, in the shop's
	// words: for one that reaches no further than the version before it,
	// the reason to buy it.
	Gives string
}

// Reaches reports whether the version works on a server of the given
// security level.
func (v SoftwareVersion) Reaches(security int) bool {
	return v.Reach == 0 || security <= v.Reach
}

// Software is a program the player can own and run.
type Software struct {
	ID          string
	Name        string
	Description string
	Versions    []SoftwareVersion
}

// Capped reports whether the program's versions differ in the servers they
// reach.
func (s *Software) Capped() bool {
	for _, v := range s.Versions {
		if v.Reach > 0 {
			return true
		}
	}
	return false
}

// Version returns the given version of the program, if it exists.
func (s *Software) Version(v int) (SoftwareVersion, bool) {
	for _, sv := range s.Versions {
		if sv.Version == v {
			return sv, true
		}
	}
	return SoftwareVersion{}, false
}

// Part is one model of a part of the gateway the shop sells: how big it is —
// MHz for a processor, MB for memory — and what it costs.
type Part struct {
	Size  int
	Price int
}

// SoftwareRef names one version of one program.
type SoftwareRef struct {
	ID      string
	Version int
}

// Start is what a new run begins with.
type Start struct {
	// Links are the servers whose addresses the player knows from the start.
	Links []*Server
	// Bank is the bank that holds the player's first account.
	Bank *Server
	// Software is installed on the gateway of a new run.
	Software []SoftwareRef
}

// The game keeps every size in MB and every speed in Mbps; disks are sold in
// TB and modems in Gbps.
const (
	MBPerTB     = 1_000_000
	MbpsPerGbps = 1000
)

// DataBand is how big a sensitive file of data is on a server of a security
// level, in MB, from the smallest to the largest: what somebody's business
// keeps grows with what guards it. A key, a record with fields — a transcript
// among them — and anything not marked sensitive are small things, and are
// not held to it.
func DataBand(security int) (smallest, largest int) {
	switch {
	case security <= 2:
		return 50_000, 200_000
	case security <= 4:
		return 200_000, 800_000
	case security <= 6:
		return 500_000, 2_000_000
	case security <= 8:
		return 2_000_000, 8_000_000
	}
	return 16_000_000, 64_000_000
}

// World is the whole catalogue.
type World struct {
	// Epoch is the world date at the moment the instance was first started.
	Epoch time.Time
	// Orgs are sorted by ID.
	Orgs []*Org
	// Servers are sorted by name, then ID.
	Servers []*Server
	// Software is sorted by name.
	Software []*Software
	// CPUs and RAM are the processors and the memory for sale, smallest
	// first.
	CPUs []Part
	RAM  []Part
	// Disks and Modems are the disks and the modems for sale, smallest and
	// slowest first, in MB and in Mbps; NICs the sets of network cards, by
	// how many, each card one relay a route may hold.
	Disks  []Part
	Modems []Part
	NICs   []Part
	Start  Start
	// Police is the server that keeps the record of an agent the police
	// booked for a small offence; nil in a world with no police, where
	// every catch ends the run.
	Police *Server

	serverByID   map[string]*Server
	serverByIP   map[netip.Addr]*Server
	softwareByID map[string]*Software
}

// ServerByID returns the server with the given ID.
func (w *World) ServerByID(id string) (*Server, bool) {
	s, ok := w.serverByID[id]
	return s, ok
}

// ServerByIP returns the server with the given address.
func (w *World) ServerByIP(ip netip.Addr) (*Server, bool) {
	s, ok := w.serverByIP[ip]
	return s, ok
}

// SoftwareByID returns the program with the given ID.
func (w *World) SoftwareByID(id string) (*Software, bool) {
	s, ok := w.softwareByID[id]
	return s, ok
}
