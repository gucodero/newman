# Benchmarks de newman

Mide el rendimiento en runtime de newman, guarda cada ejecución en un
historial, la compara con la anterior y muestra todo en gráficos.

```sh
go run ./bench                      # corre, compara con la ejecución anterior y guarda
go run ./bench -label "Lazy inline" # con una nota para reconocerla en el historial
go run ./bench -open                # además abre bench/index.html
```

Una ejecución completa tarda unos dos minutos (uno con `-compare=false`). Después abre
[`index.html`](index.html) en el navegador: funciona directo desde el disco, sin
servidor ni dependencias externas.

## Qué se mide

| Paquete | Benchmarks |
|---|---|
| runtime (`bench_test.go` en la raíz) | `Lazy.Get` en caliente, en paralelo y en su primera construcción; `Resolve` de un singleton, de una factory y de un tipo no registrado; `Has`; registrar módulos |
| [`bench/app`](app) | Un grafo con forma de servicio real (config, base de datos, caché, repositorios, servicios por petición y un handler) cableado con el código que genera newman: `runApp`, el mismo cableado escrito a mano (`Handwritten`, el mínimo posible), el arranque en frío (`ColdStart`), el primer `Resolve` en frío, que también registra los módulos (`ColdResolve`), un handler por petición a través de un `newman.Provider` (`Provider`) y `Resolve` desde el container generado |
| [`bench/scope`](scope) | Una petición con scope: `newmanBeginScope`, un handler cuyos dos repositorios comparten la transacción de la petición y `End`, que la confirma (`ScopeRequest`, también en paralelo), y lo mismo escrito a mano (`ScopeHandwritten`) |
| [`compare`](compare) | El mismo grafo de `bench/app`, con los mismos constructores, cableado con otras librerías de inyección (ver [Frente a otras librerías](#frente-a-otras-librerías)) |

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

## Frente a otras librerías

[`compare`](compare) es un módulo aparte (con su propio `go.mod`), para que
newman no dependa de las librerías con las que se compara:

| Librería | Enfoque |
|---|---|
| `newman` | Código generado por newman (`bench/app/newman_gen.go`) |
| `handwritten` | El grafo cableado a mano, con la misma semántica que newman: el mínimo posible |
| [`wire`](https://github.com/google/wire) v0.7.0 | Código generado en compilación (`wire_gen.go`); el repo está archivado |
| [`dig`](https://github.com/uber-go/dig) v1.19.0 | Contenedor con reflection |
| [`fx`](https://github.com/uber-go/fx) v1.24.0 | Framework de aplicación sobre dig |
| [`do`](https://github.com/samber/do) v2.1.0 | Contenedor con generics |

Escenarios:

| Escenario | Qué mide | Librerías |
|---|---|---|
| `ColdStart` | Construir todo el grafo desde cero, con lo que cada librería necesite antes (crear su contenedor, registrar el grafo): lo que paga la primera petición del proceso | todas |
| `Request` | Construir el handler y sus servicios por petición con los singletons ya construidos. newman lo hace como lo haría una aplicación real: un servidor singleton llama a su `newman.Provider[*Handler]` | newman, handwritten, wire, do |
| `ResolveSingleton` | Pedirle al contenedor un singleton ya construido | newman, dig, do |

Los `*Parallel` repiten `Request` y `ResolveSingleton` desde todos los núcleos.

Para que la comparación sea justa, ten en cuenta:

- **dig y fx no tienen factories**: todo es singleton, así que no hay forma
  equivalente de construir servicios por petición y no aparecen en `Request`.
  fx tampoco ofrece resolver un valor después de arrancar.
- **wire construye cada tipo una vez por llamada al inyector**. Por petición
  comparte un `UserService` y un `RequestContext` entre el handler y el
  servicio de órdenes, donde newman y do crean uno nuevo para cada
  dependencia. Hace menos trabajo (4 asignaciones frente a 7).
- **El arranque en frío de newman es el del primer `runApp`**, que no
  registra nada en el container: los módulos se registran en la primera
  búsqueda por tipo. Ese otro caso (el primer `Resolve` en frío) es
  `bench/app · ColdResolve`.

En la salida de `go run ./bench`, las otras librerías aparecen en su propia
tabla («Frente a otras librerías») y en esa sección de `index.html`. No se
comparan con la ejecución base ni cuentan para `-fail`: solo newman.

Para regenerar el cableado de wire, ejecuta `go generate ./...` en `bench/compare`.

## Opciones

| Flag | Por defecto | Uso |
|---|---|---|
| `-count` | 6 | Muestras por benchmark; con menos de 5 la prueba no detecta cambios |
| `-benchtime` | 300ms | Duración de cada muestra |
| `-bench` | `.` | Expresión regular de los benchmarks |
| `-procs` | núcleos de la máquina | Núcleos para los `*Parallel` (0 = no correrlos en paralelo) |
| `-pkgs` | `. ./bench/app ./bench/scope` | Paquetes a medir |
| `-compare` | true | Medir también las otras librerías (`bench/compare`) |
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
cambias `app/app.go` o `scope/scope.go`, regenera el cableado con
`go generate ./bench/app ./bench/scope`.
