package fabrica

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/VelosoSolutionP/esteira-qa/internal/azure"
	"github.com/VelosoSolutionP/esteira-qa/internal/gitlab"
)

var codigoTeste = map[string]string{
	"go.mod":     "module x",
	"x_test.go":  "package x",
	"Dockerfile": "FROM golang:1\nCOPY . /src\n",
}

func tarball(t *testing.T, raiz string, arqs map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for p, c := range arqs {
		_ = tw.WriteHeader(&tar.Header{Name: raiz + "/" + p, Mode: 0o644, Size: int64(len(c)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(c))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func zipado(t *testing.T, raiz string, arqs map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for p, c := range arqs {
		w, _ := zw.Create(raiz + p)
		_, _ = w.Write([]byte(c))
	}
	_ = zw.Close()
	return buf.Bytes()
}

type chamada struct {
	Metodo, Caminho string
	Corpo           map[string]any
	Lista           []any
}

type falso struct {
	mu       sync.Mutex
	chamadas []chamada
}

func (f *falso) gravar(r *http.Request) chamada {
	b, _ := io.ReadAll(r.Body)
	c := chamada{Metodo: r.Method, Caminho: r.URL.EscapedPath() + "?" + r.URL.RawQuery}
	_ = json.Unmarshal(b, &c.Corpo)
	if c.Corpo == nil {
		_ = json.Unmarshal(b, &c.Lista)
	}
	f.mu.Lock()
	f.chamadas = append(f.chamadas, c)
	f.mu.Unlock()
	return c
}

func (f *falso) achar(metodo, trecho string) *chamada {
	for i := range f.chamadas {
		if f.chamadas[i].Metodo == metodo && strings.Contains(f.chamadas[i].Caminho, trecho) {
			return &f.chamadas[i]
		}
	}
	return nil
}

func TestCriarEProtegerGitLab(t *testing.T) {
	f := &falso{}
	existe := map[string]bool{"main": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := f.gravar(r)
		if r.Header.Get("PRIVATE-TOKEN") != "tk" {
			w.WriteHeader(401)
			return
		}
		p := r.URL.EscapedPath()
		switch {
		case p == "/api/v4/projects/grupo%2Fapp" && r.Method == "GET":
			_, _ = io.WriteString(w, `{"id":7,"path_with_namespace":"grupo/app","default_branch":"main","permissions":{"project_access":{"access_level":40}}}`)
		case strings.HasSuffix(p, "/repository/archive.tar.gz"):
			_, _ = w.Write(tarball(t, "app-abc-abc", codigoTeste))
		case strings.Contains(p, "/repository/branches/"):
			b := p[strings.LastIndex(p, "/")+1:]
			if existe[strings.ReplaceAll(b, "%2F", "/")] {
				_, _ = io.WriteString(w, `{}`)
			} else {
				w.WriteHeader(404)
			}
		case strings.HasSuffix(p, "/repository/branches"):
			existe[c.Corpo["branch"].(string)] = true
			_, _ = io.WriteString(w, `{}`)
		case strings.Contains(p, "/repository/files/"):
			w.WriteHeader(404)
		case strings.HasSuffix(p, "/repository/commits"):
			_, _ = io.WriteString(w, `{"id":"c0ffee"}`)
		case strings.HasSuffix(p, "/merge_requests") && r.Method == "GET":
			_, _ = io.WriteString(w, `[]`)
		case strings.HasSuffix(p, "/merge_requests"):
			_, _ = io.WriteString(w, `{"iid":3,"web_url":"https://gitlab.exemplo/grupo/app/-/merge_requests/3","state":"opened"}`)
		case strings.Contains(p, "/protected_branches"):
			if r.Method == "DELETE" {
				w.WriteHeader(404)
				return
			}
			_, _ = io.WriteString(w, `{}`)
		case p == "/api/v4/projects/grupo%2Fapp" && r.Method == "PUT":
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("chamada inesperada: %s %s", r.Method, p)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	gl := gitlab.Novo(srv.URL, "tk")

	cr, err := CriarGitLab(context.Background(), gl, "grupo/app", Pedido{EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe",
		Ambientes: []string{"dev", "hml", "main"}, Sistemas: []string{"linux", "windows"}, PastaTemp: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Numero != 3 || cr.Destino != "main" || cr.Esteira.Arquivo != ".gitlab-ci.yml" {
		t.Errorf("%+v", cr)
	}
	cm := f.achar("POST", "/repository/commits")
	if cm == nil || cm.Corpo["branch"] != BranchEsteira || cm.Corpo["start_branch"] != "main" {
		t.Fatalf("commit: %+v", cm)
	}
	acoes := cm.Corpo["actions"].([]any)
	a0 := acoes[0].(map[string]any)
	if len(acoes) != 2 || a0["file_path"] != ".gitlab-ci.yml" || a0["action"] != "create" || !strings.Contains(a0["content"].(string), "portao-qa:") {
		t.Errorf("ações: %v", acoes)
	}
	if mr := f.achar("POST", "/merge_requests"); mr == nil || mr.Corpo["target_branch"] != "main" || mr.Corpo["source_branch"] != BranchEsteira {
		t.Errorf("MR: %+v", mr)
	}

	passos, err := ProtegerGitLab(gl, "grupo/app", []string{"dev", "hml", "main"})
	if err != nil {
		t.Fatal(err)
	}
	if len(passos) != 6 || !existe["dev"] || !existe["hml"] {
		t.Errorf("passos: %+v", passos)
	}
	pb := f.achar("POST", "/protected_branches")
	if pb == nil || pb.Corpo["push_access_level"] != float64(0) || pb.Corpo["allow_force_push"] != false {
		t.Errorf("proteção: %+v", pb)
	}
	if put := f.achar("PUT", "/projects/grupo%2Fapp"); put == nil || put.Corpo["only_allow_merge_if_pipeline_succeeds"] != true {
		t.Errorf("pipeline verde: %+v", put)
	}
}

func TestCriarEProtegerAzure(t *testing.T) {
	f := &falso{}
	refs := map[string]string{"main": "aaa", "dev": "bbb"}
	politicas := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := f.gravar(r)
		if r.Header.Get("Authorization") != "Basic OnRr" { // ":tk"
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("api-version") != "7.1" {
			t.Errorf("sem api-version: %s", r.URL)
		}
		p := r.URL.Path
		q := r.URL.Query()
		switch {
		case p == "/org/proj/_apis/git/repositories/app":
			_, _ = io.WriteString(w, `{"id":"R1","name":"app","defaultBranch":"refs/heads/main","webUrl":"https://dev.azure.com/org/proj/_git/app"}`)
		case strings.HasSuffix(p, "/items") && q.Get("$format") == "zip":
			_, _ = w.Write(zipado(t, "app/", codigoTeste))
		case strings.HasSuffix(p, "/items"):
			w.WriteHeader(404)
		case strings.HasSuffix(p, "/refs") && r.Method == "GET":
			b := strings.TrimPrefix(q.Get("filter"), "heads/")
			if s, ok := refs[b]; ok {
				_, _ = io.WriteString(w, `{"value":[{"name":"refs/heads/`+b+`","objectId":"`+s+`"}]}`)
			} else {
				_, _ = io.WriteString(w, `{"value":[]}`)
			}
		case strings.HasSuffix(p, "/refs"):
			n := c.Lista[0].(map[string]any)["name"].(string)
			refs[strings.TrimPrefix(n, "refs/heads/")] = "novo"
			_, _ = io.WriteString(w, `{"value":[]}`)
		case strings.HasSuffix(p, "/pushes"):
			_, _ = io.WriteString(w, `{}`)
		case strings.HasSuffix(p, "/pullrequests") && r.Method == "GET":
			_, _ = io.WriteString(w, `{"value":[]}`)
		case strings.HasSuffix(p, "/pullrequests"):
			_, _ = io.WriteString(w, `{"pullRequestId":12,"status":"active"}`)
		case p == "/org/proj/_apis/pipelines" && r.Method == "GET":
			_, _ = io.WriteString(w, `{"value":[]}`)
		case p == "/org/proj/_apis/pipelines":
			_, _ = io.WriteString(w, `{"id":5}`)
		case p == "/org/proj/_apis/policy/configurations" && r.Method == "GET":
			_, _ = io.WriteString(w, `{"value":[]}`)
		case p == "/org/proj/_apis/policy/configurations":
			politicas++
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("chamada inesperada: %s %s", r.Method, p)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	az := azure.Novo(srv.URL+"/org", "tk")

	cr, err := CriarAzure(context.Background(), az, "proj", "app", Pedido{EqaCommit: "abc", PeCommit: "def", PeRepo: "dono/pe",
		Ambientes: []string{"dev", "hml", "main"}, Sistemas: []string{"linux", "windows"}, PastaTemp: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Numero != 12 || cr.Destino != "dev" || cr.URL != "https://dev.azure.com/org/proj/_git/app/pullrequest/12" {
		t.Errorf("%+v", cr)
	}
	if len(cr.Esteira.Receitas) != 1 || !strings.Contains(cr.Esteira.CI, "imagem_1") {
		t.Errorf("o zip não foi lido direito: %+v\n%s", cr.Esteira.Receitas, cr.Esteira.CI)
	}
	ps := f.achar("POST", "/pushes")
	if ps == nil {
		t.Fatal("sem push")
	}
	ru := ps.Corpo["refUpdates"].([]any)[0].(map[string]any)
	ch := ps.Corpo["commits"].([]any)[0].(map[string]any)["changes"].([]any)[0].(map[string]any)
	if ru["name"] != "refs/heads/"+BranchEsteira || ru["oldObjectId"] != "bbb" || ch["changeType"] != "add" ||
		ch["item"].(map[string]any)["path"] != "/azure-pipelines.yml" {
		t.Errorf("push: %v %v", ru, ch)
	}
	if pr := f.achar("POST", "/pullrequests"); pr == nil || pr.Corpo["targetRefName"] != "refs/heads/dev" {
		t.Errorf("PR: %+v", pr)
	}

	passos, err := ProtegerAzure(az, "proj", "app", []string{"dev", "hml", "main"})
	if err != nil {
		t.Fatal(err)
	}
	if politicas != 3 || refs["hml"] != "novo" || len(passos) != 5 {
		t.Errorf("políticas=%d passos=%+v", politicas, passos)
	}
	pol := f.achar("POST", "/policy/configurations")
	st := pol.Corpo["settings"].(map[string]any)
	if pol.Corpo["isBlocking"] != true || st["buildDefinitionId"] != float64(5) {
		t.Errorf("política: %+v", pol.Corpo)
	}
}
