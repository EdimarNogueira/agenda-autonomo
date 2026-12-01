package agenda

import (
	"sort"
	"time"
)

// PassoPadrao é o intervalo entre as opções de horário mostradas ao cliente.
const PassoPadrao = 30 * time.Minute

// HorariosLivres calcula os horários de início possíveis para um serviço de
// `duracao` no `dia`, dentro do expediente, sem cruzar com `ocupados` e sem
// oferecer horários que já passaram (`agora`).
//
// Exemplo: expediente 9h–12h, serviço de 60 min, ocupado 10h–10h30, passo de 30 min
// → 9h00 e 10h30 e 11h00 (9h30 cruzaria com 10h, 10h com o próprio ocupado).
func HorariosLivres(p Profissional, duracao time.Duration, dia time.Time, ocupados []Intervalo, agora time.Time, passo time.Duration) []time.Time {
	if duracao <= 0 || passo <= 0 || !p.AtendeNoDia(dia.Weekday()) {
		return nil
	}
	exp := p.Expediente(dia)

	ord := make([]Intervalo, len(ocupados))
	copy(ord, ocupados)
	sort.Slice(ord, func(i, j int) bool { return ord[i].Inicio.Before(ord[j].Inicio) })

	var livres []time.Time
	for ini := exp.Inicio; !ini.Add(duracao).After(exp.Fim); ini = ini.Add(passo) {
		if ini.Before(agora) {
			continue
		}
		cand := Intervalo{Inicio: ini, Fim: ini.Add(duracao)}
		if !cruzaAlgum(cand, ord) {
			livres = append(livres, ini)
		}
	}
	return livres
}

func cruzaAlgum(c Intervalo, ord []Intervalo) bool {
	for _, o := range ord {
		if !o.Inicio.Before(c.Fim) { // ordenado: daqui em diante todos começam depois
			return false
		}
		if c.Sobrepoe(o) {
			return true
		}
	}
	return false
}

// CabeNoExpediente diz se o intervalo inteiro está dentro do expediente daquele dia.
func CabeNoExpediente(p Profissional, i Intervalo) bool {
	if !p.AtendeNoDia(i.Inicio.Weekday()) {
		return false
	}
	exp := p.Expediente(i.Inicio)
	return !i.Inicio.Before(exp.Inicio) && !i.Fim.After(exp.Fim)
}
