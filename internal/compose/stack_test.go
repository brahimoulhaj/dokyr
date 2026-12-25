package compose

import (
	"os/exec"
	"strings"
	"testing"

	"panel/internal/store"
)

func stackOf(vars map[string]string) Stack {
	return Stack{
		Project: "shop-abc", Vars: vars, Dir: "/etc/dokploy/compose/shop-abc/code", EnvFile: "/etc/dokploy/compose/shop-abc/code/.env",
		Files:   map[string]string{"/etc/dokploy/compose/shop-abc/files/php.ini": "memory_limit=1G", "/etc/dokploy/compose/shop-abc/files/prom.yml": "targets: ['db:9187']"},
		Network: "dokploy-network",
		Name:    func(service string, _ bool) string { return "shop-" + service },
		Host:    func(service string) string { return "shop-abc-" + service },
	}
}

func textOf(notes []Note) string {
	var out []string
	for _, n := range notes {
		out = append(out, n.App+" "+n.Kind+": "+n.Text)
	}
	return strings.Join(out, "\n")
}

func TestConvertStack(t *testing.T) {
	r, err := ConvertStack([]byte(`
x-defaults: &defaults
  environment: &env
    TZ: ${TZ:-UTC}
  mem_limit: 256m
services:
  db:
    <<: *defaults
    image: mariadb:${DB_VERSION}
    container_name: shop-db-1
    env_file: .env
    environment:
      <<: *env
      MARIADB_PASSWORD: "${DB_PASSWORD:?needed}"
      EMPTY: ${NOWHERE}
    networks: [default, dokploy-network]
    volumes: [data:/var/lib/mysql, named:/named, ext:/ext]
  web:
    build: .
    ports: ["127.0.0.1:${WEB_PORT}:80", "9000-9001:9000-9001/udp", "3000"]
    environment:
      - DB_HOST=db
      - DB_NAME=db
      - DATABASE_URL=mysql://db:db@db:3306/db
      - PRICE=$$5
      - FROM_SHELL
      - UNSET
    volumes:
      - ../files/php.ini:/usr/local/etc/php/php.ini:ro
      - ../files/prom.yml:/etc/prom.yml
      - ./src:/src
      - /cache
    entrypoint: ["/run.sh"]
    command: serve --db db:3306 --password ${DB_PASSWORD}
    labels:
      - traefik.http.routers.mine.rule=Host(`+"`shop.example`"+`)
  redis:
    image: redis:7
    command: --requirepass ${DB_PASSWORD}
  broken:
    restart: always
volumes:
  data:
  named: {name: "real-${DB_VERSION}"}
  ext: {external: true}
`), stackOf(map[string]string{"DB_VERSION": "11", "DB_PASSWORD": "pa$$word${X", "WEB_PORT": "8080", "FROM_SHELL": "yes", "BASE": "a", "NESTED": "${BASE}/b"}))
	if err != nil {
		t.Fatal(err)
	}
	notes := textOf(r.Notes)
	if len(r.Apps) != 3 || strings.Join(r.Services, " ") != "db web redis" {
		t.Fatalf("services = %v\n%s", r.Services, notes)
	}
	db, web, redis := r.Apps[0], r.Apps[1], r.Apps[2]
	if db.Image != "mariadb:11" || db.MemoryMB != 256 || db.Environment["TZ"] != "UTC" || db.Environment["MARIADB_PASSWORD"] != "pa$$word${X" ||
		db.Environment["WEB_PORT"] != "8080" || db.Environment["NESTED"] != "a/b" {
		t.Fatalf("db = %+v", db)
	}
	if v, ok := db.Environment["EMPTY"]; !ok || v != "" {
		t.Fatalf("db environment = %v", db.Environment)
	}
	if db.Mounts[0].Source != "shop-abc_data" || db.Mounts[1].Source != "real-11" || db.Mounts[2].Source != "ext" {
		t.Fatalf("db mounts = %+v", db.Mounts)
	}
	if r.Containers["db"] != "shop-db-1" || !r.Shared["db"] || r.Shared["web"] {
		t.Fatalf("containers = %v, shared = %v", r.Containers, r.Shared)
	}
	if web.Image != "shop-abc-web" || web.Port != 80 || web.StartCommand != "/run.sh serve --db shop-abc-db:3306 --password 'pa$$word${X'" {
		t.Fatalf("web = %+v", web)
	}
	// The host changes; the user, the password and the database that share its name do not.
	if e := web.Environment; e["DB_HOST"] != "shop-abc-db" || e["DB_NAME"] != "db" || e["DATABASE_URL"] != "mysql://db:db@shop-abc-db:3306/db" || e["PRICE"] != "$5" || e["FROM_SHELL"] != "yes" {
		t.Fatalf("web environment = %v", e)
	}
	if _, ok := web.Environment["UNSET"]; ok {
		t.Fatal("a variable the stack does not have must be left out")
	}
	wantPorts := []store.AppPort{{HostIP: "127.0.0.1", HostPort: 8080, ContainerPort: 80, Protocol: "tcp"},
		{HostPort: 9000, ContainerPort: 9000, Protocol: "udp"}, {HostPort: 9001, ContainerPort: 9001, Protocol: "udp"}}
	if len(web.Ports) != 3 || web.Ports[0] != wantPorts[0] || web.Ports[1] != wantPorts[1] || web.Ports[2] != wantPorts[2] {
		t.Fatalf("web ports = %+v", web.Ports)
	}
	wantMounts := []store.AppMount{
		{Type: "file", Target: "/usr/local/etc/php/php.ini", ReadOnly: true, Content: "memory_limit=1G"},
		{Type: "file", Target: "/etc/prom.yml", Content: "targets: ['db:9187']"},
		{Type: "bind", Source: "/etc/dokploy/compose/shop-abc/code/src", Target: "/src"},
		{Type: "volume", Source: "shop-abc-shop-web-cache", Target: "/cache"},
	}
	for i, m := range wantMounts {
		if len(web.Mounts) != len(wantMounts) || web.Mounts[i] != m {
			t.Fatalf("web mounts = %+v", web.Mounts)
		}
	}
	if err := store.ValidateAppMounts(web.Mounts); err != nil {
		t.Fatal(err)
	}
	if redis.StartCommand != "" {
		t.Fatalf("redis = %+v", redis)
	}
	for _, want := range []string{
		"${NOWHERE} has no value", "DB_NAME contains db, also the name of a service", "DB_HOST now points at the app shop-db",
		"the file /etc/prom.yml names the service db", "Traefik labels", "built from source", "It starts empty here",
		"redis skipped: command (--requirepass ${DB_PASSWORD}): arguments only", "service broken has no image",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "pa$$word") {
		t.Errorf("notes show a password:\n%s", notes)
	}
}

// The shell the panel starts an app with must run the arguments Compose would.
func TestStackCommandKeepsItsArguments(t *testing.T) {
	vars := map[string]string{"P": "pa$$word${X;*`"}
	for command, want := range map[string][]string{
		"printf '%s\\n' --pass ${P}":            {"--pass", vars["P"]},
		`printf "%s\n" "a b" 'c "d"' e\ f ""`:   {"a b", `c "d"`, "e f", ""},
		`sh -c "printf '%s\n' one && echo two"`: {"one", "two"},
		`["printf", "%s\\n", "${P}", "x y"]`:    {vars["P"], "x y"},
	} {
		r, err := ConvertStack([]byte("services:\n  web:\n    image: x\n    command: "+yamlScalar(command)+"\n"), stackOf(vars))
		if err != nil || len(r.Apps) != 1 {
			t.Fatalf("%s: %v", command, err)
		}
		out, err := exec.Command("/bin/sh", "-c", r.Apps[0].StartCommand).CombinedOutput()
		if err != nil || string(out) != strings.Join(want, "\n")+"\n" {
			t.Errorf("%s became %s, which prints %q (%v), want %q", command, r.Apps[0].StartCommand, out, err, want)
		}
	}
	r, err := ConvertStack([]byte("services:\n  web:\n    image: x\n    command: run ${P}\n"), stackOf(map[string]string{"P": "it's"}))
	if err != nil || r.Apps[0].StartCommand != "" || !strings.Contains(textOf(r.Notes), "command (run ${P}): a quote") {
		t.Errorf("unclosed quote: %+v, %v", r, err)
	}
}

// yamlScalar writes a command as YAML: a list as it is, text in single quotes.
func yamlScalar(s string) string {
	if strings.HasPrefix(s, "[") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func TestStackBindIsAFolder(t *testing.T) {
	r, err := ConvertStack([]byte("services:\n  db:\n    image: x\n    volumes:\n      - {type: bind, source: data, target: /a}\n      - {type: volume, source: data, target: /b}\n      - {type: bind, source: /srv, target: /c}\n"), stackOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	m := r.Apps[0].Mounts
	if len(m) != 3 || m[0].Type != "bind" || m[0].Source != "/etc/dokploy/compose/shop-abc/code/data" || m[1].Source != "shop-abc_data" || m[2].Source != "/srv" {
		t.Fatalf("mounts = %+v", m)
	}
}

func TestStackVariables(t *testing.T) {
	vars := map[string]string{"A": "1", "E": "", "D": "$A"}
	for in, want := range map[string]string{
		"${A}": "1", "$A/x": "1/x", "${E:-d}": "d", "${E-d}": "", "${M-d}": "d", "${M:-${A}}": "1", "${A:+set}": "set", "${M:+set}": "",
		"$${A}": "${A}", "${D}": "$A", "${M}": "",
	} {
		if got := fill(in, vars, func(string) {}); got != want {
			t.Errorf("fill(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStackAliasesAreBounded(t *testing.T) {
	file := "x0: &a0 [1,1,1,1,1,1,1,1,1,1]\n"
	for i := '1'; i <= '8'; i++ {
		prev := "*a" + string(i-1)
		file += "x" + string(i) + ": &a" + string(i) + " [" + strings.TrimSuffix(strings.Repeat(prev+",", 10), ",") + "]\n"
	}
	r, err := ConvertStack([]byte(file+"services:\n  web:\n    image: nginx\n    x-all: *a8\n"), stackOf(nil))
	if err == nil && len(r.Apps) > 0 {
		t.Fatalf("converted a file that grows without bound: %d apps", len(r.Apps))
	}
}
