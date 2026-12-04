# Benchmarks de newman

Mide el rendimiento en runtime de newman, guarda cada ejecución en un
historial, la compara con la anterior y muestra todo en gráficos.

```sh
go run ./bench                      # corre, compara con la ejecución anterior y guarda
go run ./bench -label "Lazy inline" # con una nota para reconocerla en el historial
go run ./bench -open                # además abre bench/index.html
```

Una ejecución completa tarda cerca de un minuto. Después abre
[`index.html`](index.html) en el navegador: funciona directo desde el disco, sin
servidor ni dependencias externas.

## Qué se mide

| Paquete | Benchmarks |
|---|---|
| runtime (`bench_test.go` en la raíz) | `Lazy.Get` en caliente, en paralelo y en su primera construcción; `Resolve` de un singleton, de una factory y de un tipo no registrado; `Has`; registrar módulos |
| [`bench/app`](app) | Un grafo con forma de servicio real (config, base de datos, caché, repositorios, servicios por petición y un handler) cableado con el código que genera newman: `runApp`, el mismo cableado escrito a mano (`Handwritten`, el mínimo posible), el arranque en frío (`ColdStart`) y `Resolve` desde el container generado |

Cada benchmark se corre con 1 núcleo. Los `*Parallel` se corren además con
todos los núcleos de la máquina (`-procs`), para detectar contención entre
goroutines.

## Cómo se compara

Cada benchmark se mide `-count` veces (6 por defecto). Para cada uno se compara
la **mediana** de ns/op con la de la ejecución base, y la prueba **U de
Mann-Whitney** (la misma que usa benchstat) dice si la diferencia es real o
ruido. Un cambio cuenta como mejora o empeoramiento solo si:

- la prueba da p < `-alpha` (0.05), y
- la diferencia supera `-threshold` (10 %).

El umbral evita falsas alarmas: en una laptop, dos ejecuciones del mismo código
suelen variar 2–5 %. Si la base se midió en otra CPU o con otra versión de Go,
la comparación lo avisa.

## Opciones

| Flag | Por defecto | Uso |
|---|---|---|
| `-count` | 6 | Muestras por benchmark; con menos de 5 la prueba no detecta cambios |
| `-benchtime` | 300ms | Duración de cada muestra |
| `-bench` | `.` | Expresión regular de los benchmarks |
| `-procs` | núcleos de la máquina | Núcleos para los `*Parallel` (0 = no correrlos en paralelo) |
| `-pkgs` | `. ./bench/app` | Paquetes a medir |
| `-label` | — | Nota de la ejecución |
| `-base` | la anterior | Ejecución base: id, commit o label |
| `-threshold` | 10 | Cambio mínimo en % |
| `-alpha` | 0.05 | Nivel de significancia |
| `-no-save` | false | Comparar sin guardar |
| `-fail` | false | Terminar con código 1 si algo empeora (para CI) |
| `-open` | false | Abrir `index.html` al terminar |

## Archivos

- `results/history.json`: el historial, con todas las muestras de cada ejecución,
  el commit (con `*` si había cambios sin commitear), la CPU y la versión de Go.
- `results/data.js`: copia del historial que carga `index.html`. Se regenera en
  cada ejecución; no se edita a mano.

Los números dependen de la máquina: compara ejecuciones de la misma CPU. Si
cambias `app/app.go`, regenera el cableado con `go generate ./bench/app`.
