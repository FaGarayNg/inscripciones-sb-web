// Abanderado o escolta titular de la lista cargada por la secretaría.
// El curso se guarda como texto libre (ej. "1° A").
// order es el orden de subida: la posición en que fue cargado.
export interface Abanderado {
  id: string;
  name: string;
  dni: string;
  curso: string;
  order: number;
}
