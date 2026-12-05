# Instrucciones para agentes

Para **usar** newman en otro proyecto, lee [llms.txt](llms.txt). Este archivo es
para **trabajar en el repositorio de newman**.

## Antes de terminar un cambio

```sh
gofmt -l .        # sin salida
go vet ./...
go test ./...
```

## Cómo está organizado

`internal/config` (newman.yaml) → `internal/analysis` (go/packages) →
`internal/depgraph` (DAG) → `internal/codegen` (newman_gen.go), orquestados
por `gen`. Los diagnósticos viven en `internal/diag` y el CLI,
en `cmd/newman`. La raíz es el paquete de runtime: solo librería estándar.

## Reglas

- **La salida es un contrato.** Cada fixture de
  `gen/testdata` guarda lo que newman escribe para él:
  `newman_gen.go.golden`, `warnings.golden`, `program.golden` (la salida de
  `-inspect`), `structs.golden` (los `newman_structs_gen.go` de los módulos
  desde structs) y `diagnostics.golden`. Un cambio de salida tiene que ser
  intencional: regenera con `go test ./gen -update` y revisa el
  diff entero.
- **Diagnósticos:** cada uno se reporta con `diags.Report(diag.<Código>, ...)`.
  Un problema nuevo lleva un código nuevo en `internal/diag/codes.go`, con
  título y explicación (qué pasa y cómo corregirlo), y un fixture que lo
  produzca: `TestEveryCodeIsTested` falla si no. Un código nunca cambia de
  significado ni se reutiliza. Después de tocar `codes.go`, regenera
  `doc/diagnostics.md` con `go test ./internal/diag -update`.
- **Mensajes:** en inglés, en minúscula, con la corrección en las líneas de
  detalle. Las posiciones apuntan a lo que hay que cambiar.
- **Una sola forma de hacer cada cosa:** ante una construcción ambigua, newman
  la rechaza con un diagnóstico; no elige por el usuario.
- **Refactors:** el código generado de todos los fixtures, ejemplos y el bench
  tiene que quedar igual. Compáralo con un binario compilado desde `main`.
- **newman.yaml:** una clave nueva va en `internal/config`, en
  `newman.schema.json` (`TestSchema` los compara) y en el README. Las claves
  desconocidas son errores, nunca se ignoran.
- **API pública:** el runtime (la raíz) y `gen`, que usan otros generadores
  como netman. Un cambio incompatible en ellas, o en la salida de `-json` e
  `-inspect`, se anota en "Cambios incompatibles" del README.
- **Idioma:** documentación (README, explicaciones de los códigos, este
  archivo) en español; código, comentarios, mensajes y tests en inglés.
- **Go:** el mínimo es el de `go.mod`. Con cada versión nueva de Go, corre
  `GOTOOLCHAIN=go1.X.Y go test ./...` y, si falla al cargar paquetes, sube
  `golang.org/x/tools`.
