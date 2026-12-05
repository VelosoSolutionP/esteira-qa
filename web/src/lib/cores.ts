// Cores das séries (validadas para daltonismo e contraste no fundo #11141b). Ordem fixa: a cor
// segue o repositório, nunca a posição no ranking.
export const CORES_SERIE: string[] = ["#338ced", "#e76624", "#00a888", "#d28e05"];
export const corSerie = (i: number) => CORES_SERIE[i % CORES_SERIE.length] ?? "#338ced";
