// Package config carrega o qa.ini do projeto: ambientes autorizados, segurança e política do portão.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/VelosoSolutionP/esteira-qa/internal/ini"
)

const ArquivoPadrao = "qa.ini"

type Ambiente struct {
	Nome           string
	URL            string
	Permitido      bool
	PermiteEscrita bool // POST/PUT/PATCH/DELETE pelo runner de API
}

type Portao struct {
	MaxDefeitosCriticos   int
	MaxDefeitosAltos      int
	MaxDefeitosMedios     int // -1 = sem limite
	CoberturaMinima       int // % de requisitos exercitados; só vale se houver requisitos
	AprovacaoMinima       int // % passou/(passou+falhou); 0 = não exige
	PermitirNaoExecutados bool
	PermitirBloqueados    bool
	FalhaSemTriagem       string // barrar | avisar
	ExigirExecucao        bool   // rodada sem nenhuma execução é barrada
}

type Config struct {
	Caminho            string
	Projeto            string
	PastaEstado        string
	Ambientes          []Ambiente
	HostsBloqueados    []string
	ArquivosProtegidos []*regexp.Regexp
	Portao             Portao
}

var protegidosPadrao = []string{
	`(^|/)\.env($|\.(local|prod|production|dev|development|staging|hml)$)`,
	`(^|/)\.(npmrc|netrc|git-credentials|pgpass)$`,
	`(^|/)id_(rsa|ecdsa|ed25519)$`,
	`\.(pem|key|p12|pfx|jks|keystore)$`,
	`(^|/)(storage-?state|auth|cookies?)[^/]*\.json$`,
	`(^|/)\.(aws|ssh|kube)/`,
}

func Padrao() *Config {
	c := &Config{
		Projeto:     "projeto",
		PastaEstado: ".qa",
		Ambientes:   []Ambiente{{Nome: "local", URL: "http://localhost", Permitido: true, PermiteEscrita: true}},
		Portao: Portao{
			MaxDefeitosCriticos: 0, MaxDefeitosAltos: 0, MaxDefeitosMedios: -1,
			CoberturaMinima: 100, FalhaSemTriagem: "barrar", ExigirExecucao: true,
		},
	}
	for _, p := range protegidosPadrao {
		c.ArquivosProtegidos = append(c.ArquivosProtegidos, regexp.MustCompile(p))
	}
	return c
}

// Carregar lê o qa.ini; se o arquivo não existir, devolve o padrão (zero configuração na CI).
func Carregar(caminho string) (*Config, error) {
	c := Padrao()
	if caminho == "" {
		caminho = ArquivoPadrao
	}
	a, err := ini.Ler(caminho)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", caminho, err)
	}
	c.Caminho = caminho
	p := a.Secao("Projeto")
	c.Projeto = p.Texto("Nome", c.Projeto)
	c.PastaEstado = p.Texto("PastaEstado", c.PastaEstado)

	if amb := a.ComPrefixo("Ambiente."); len(amb) > 0 {
		c.Ambientes = nil
		for _, s := range amb {
			c.Ambientes = append(c.Ambientes, Ambiente{
				Nome:           s.Nome[len("Ambiente."):],
				URL:            strings.TrimRight(s.Texto("Url", ""), "/"),
				Permitido:      s.Bool("Permitido", false),
				PermiteEscrita: s.Bool("PermiteEscrita", false),
			})
		}
	}
	seg := a.Secao("Seguranca")
	c.HostsBloqueados = seg.Lista("HostsBloqueados")
	for _, p := range seg.Lista("ArquivosProtegidos") {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("[Seguranca] ArquivosProtegidos: %w", err)
		}
		c.ArquivosProtegidos = append(c.ArquivosProtegidos, re)
	}

	g := a.Secao("Portao")
	d := c.Portao
	c.Portao = Portao{
		MaxDefeitosCriticos:   g.Int("MaxDefeitosCriticos", d.MaxDefeitosCriticos),
		MaxDefeitosAltos:      g.Int("MaxDefeitosAltos", d.MaxDefeitosAltos),
		MaxDefeitosMedios:     g.Int("MaxDefeitosMedios", d.MaxDefeitosMedios),
		CoberturaMinima:       g.Int("CoberturaMinima", d.CoberturaMinima),
		AprovacaoMinima:       g.Int("AprovacaoMinima", d.AprovacaoMinima),
		PermitirNaoExecutados: g.Bool("PermitirNaoExecutados", d.PermitirNaoExecutados),
		PermitirBloqueados:    g.Bool("PermitirBloqueados", d.PermitirBloqueados),
		FalhaSemTriagem:       strings.ToLower(g.Texto("FalhaSemTriagem", d.FalhaSemTriagem)),
		ExigirExecucao:        g.Bool("ExigirExecucao", d.ExigirExecucao),
	}
	return c, nil
}

func (c *Config) Ambiente(nome string) (Ambiente, bool) {
	for _, a := range c.Ambientes {
		if strings.EqualFold(a.Nome, nome) {
			return a, true
		}
	}
	return Ambiente{}, false
}

// AutorizarURL confere se a URL pertence a um ambiente permitido e não a um host bloqueado.
// Localhost só é aceito se algum ambiente permitido apontar para localhost.
func (c *Config) AutorizarURL(bruta string) (Ambiente, error) {
	u, err := url.Parse(bruta)
	if err != nil || u.Host == "" {
		return Ambiente{}, fmt.Errorf("URL inválida: %q", bruta)
	}
	host := strings.ToLower(u.Hostname())
	for _, b := range c.HostsBloqueados {
		b = strings.ToLower(b)
		if host == b || strings.HasSuffix(host, "."+b) {
			return Ambiente{}, fmt.Errorf("host %s está em [Seguranca] HostsBloqueados", host)
		}
	}
	for _, a := range c.Ambientes {
		if !a.Permitido {
			continue
		}
		base, err := url.Parse(a.URL)
		if err != nil {
			continue
		}
		bh := strings.ToLower(base.Hostname())
		if bh == host || (ehLocal(bh) && ehLocal(host)) {
			if base.Port() == "" || base.Port() == u.Port() || ehLocal(bh) {
				return a, nil
			}
		}
	}
	return Ambiente{}, fmt.Errorf("host %s não pertence a nenhum ambiente permitido no qa.ini", host)
}

func ehLocal(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }

// Protegido diz se o caminho é de segredo/sessão (o gancho do Claude Code nega ler e escrever).
func (c *Config) Protegido(caminho string) bool {
	p := strings.ReplaceAll(caminho, `\`, "/")
	for _, re := range c.ArquivosProtegidos {
		if re.MatchString(p) {
			return true
		}
	}
	return false
}

const Modelo = `; Esteira QA. Credenciais ficam em variáveis de ambiente, nunca aqui.
[Projeto]
Nome={{projeto}}
PastaEstado=.qa

; Um bloco por ambiente. O runner de API e o gancho só aceitam URLs de ambientes Permitido=sim.
[Ambiente.local]
Url=http://localhost:8080
Permitido=sim
PermiteEscrita=sim

[Ambiente.hml]
Url=https://hml.exemplo.test
Permitido=sim
PermiteEscrita=nao      ; leitura apenas: POST/PUT/PATCH/DELETE são recusados

[Seguranca]
HostsBloqueados=        ; ex.: app.exemplo.com.br (produção)

; Política do "eqa portao": 0 aprovado, 1 barrado, 2 erro (igual ao pe esteira conferir).
[Portao]
MaxDefeitosCriticos=0
MaxDefeitosAltos=0
MaxDefeitosMedios=-1    ; -1 = sem limite
CoberturaMinima=100     ; % de requisitos com cenário executado (só se houver requisitos)
AprovacaoMinima=0       ; % passou/(passou+falhou); 0 = não exige
PermitirNaoExecutados=nao
PermitirBloqueados=nao
FalhaSemTriagem=barrar  ; falha sem achado classificado: barrar | avisar
ExigirExecucao=sim
`
