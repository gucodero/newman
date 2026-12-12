<h1 align="center"><img src="doc/gopher-logo.svg" alt="newman" width="200"></h1>

<img src="doc/gopher.svg" alt="El gopher de newman: un constructor con casco y llave inglesa" width="150" align="right">

Inyector de dependencias para Go basado en **convención de nombres** y
**generación de código**.

- Detecta constructores por su sufijo: `New<Nombre>Factory`,
  `New<Nombre>Singleton` y `New<Nombre>Scoped`.
- Construye un **grafo acíclico dirigido (DAG)** con todas las dependencias y
  reporta ciclos, dependencias faltantes y duplicados **antes de compilar**,
  con posiciones `archivo:línea:columna`.
- Genera el cableado en `newman_gen.go`: los singletons son **lazy** y el
  entry point `runApp(NewmanApplication)` resuelve todo **sin reflection**.
- Un constructor puede pedir un **`newman.Provider[T]`** en vez de un `T`:
  recibe una función que resuelve el módulo cuando la llama. Así un singleton
  crea un objeto nuevo en cada petición sin buscar nada en runtime.
- Con **scopes**, un valor puede ser uno por petición (la transacción, el
  usuario autenticado) y compartirse dentro de ella; newman valida al generar
  que ningún singleton dependa de él y lo cierra al terminar la petición.
- Un **provider con argumentos** (`newman.Provider1[UserID, *Report]`)
  construye una factory que además necesita un dato de runtime, como el
  usuario de la petición (`//newman:arg user`).
- Un tipo puede tener **varias instancias**: una por defecto y otras con un
  identificador (`//newman:named replica`), que los consumidores eligen con
  `//newman:inject db=replica`. **`newman.All[T]`** las recibe todas: rutas,
  health checks, plugins.
- **`//newman:bind Store`** hace que un constructor que devuelve `*SQLStore`
  provea también la interfaz `Store`, y **`//newman:eager`** construye un
  singleton al arrancar, para fallar al inicio y no en la primera petición.
- Para lo que se decide en runtime (elegir una instancia según la
  configuración, introspección, registro a mano) existe además un
  [container](#el-container-en-runtime) con `newman.Resolve[T]`. Si no lo usas,
  no llega a tu binario.

```go
func NewDBSingleton(cfg *Config) (*sql.DB, error)          // una sola instancia, creada al primer uso
func NewUserServiceFactory(db *sql.DB) *UserService        // instancia nueva en cada resolución

// un singleton que crea un *UserService por petición
func NewHandlerSingleton(newSvc newman.Provider[*UserService]) *Handler

func NewmanApplication(h *Handler) error { ... }           // tu aplicación

func main() {
	if err := runApp(NewmanApplication); err != nil {        // generado por newman
		log.Fatal(err)
	}
}
```

## Índice

- [Instalación](#instalación)
- [Inicio rápido](#inicio-rápido)
- [Convenciones](#convenciones)
- [newman.yaml: reglas propias](#newmanyaml-reglas-propias)
- [Factory vs Singleton](#factory-vs-singleton)
- [Singletons al arrancar: //newman:eager](#singletons-al-arrancar-newmaneager)
- [Providers: resolver cuando se necesita](#providers-resolver-cuando-se-necesita)
- [Providers con argumentos: //newman:arg](#providers-con-argumentos-newmanarg)
- [Scopes: valores por petición](#scopes-valores-por-petición)
- [Varias instancias del mismo tipo](#varias-instancias-del-mismo-tipo)
- [Colecciones: newman.All](#colecciones-newmanall)
- [Enlazar interfaces: //newman:bind](#enlazar-interfaces-newmanbind)
- [Entry point: NewmanApplication y runApp](#entry-point-newmanapplication-y-runapp)
- [Cierre de singletons](#cierre-de-singletons)
- [Reemplazar módulos en pruebas](#reemplazar-módulos-en-pruebas)
- [Errores detectados en generación](#errores-detectados-en-generación)
- [Errores en tiempo de ejecución](#errores-en-tiempo-de-ejecución)
- [CLI](#cli)
- [El código generado](#el-código-generado)
- [El container en runtime](#el-container-en-runtime)
- [Reglas y limitaciones](#reglas-y-limitaciones)
- [Arquitectura](#arquitectura)
- [Ejemplos y pruebas](#ejemplos-y-pruebas)
- [Benchmarks](#benchmarks)
- [Como librería: `gen`](#como-librería-gen)
- [Cambios incompatibles](#cambios-incompatibles)

## Instalación

```sh
go get github.com/keltam-labs/newman
```

Requiere Go 1.26 o superior, y está probado hasta Go 1.27. El paquete de runtime
(`github.com/keltam-labs/newman`) sólo depende de la librería estándar; las
dependencias del generador (`golang.org/x/tools`, `github.com/dominikbraun/graph`)
no llegan a tu binario.

El generador lee los paquetes que compila tu comando `go`, y eso depende de
`golang.org/x/tools`: si una versión nueva de Go da un error interno al generar,
actualiza newman.

## Inicio rápido

1. Escribe tus constructores siguiendo la convención:

```go
// config/config.go
package config

type Config struct{ DSN string }

func NewConfigSingleton() (*Config, error) { return &Config{DSN: "memory://"}, nil }
```

```go
// store/store.go
package store

type Store interface{ Get(key string) string }

// El tipo de retorno es la clave del módulo: aquí es la interfaz store.Store.
func NewStoreSingleton(cfg *config.Config) (Store, error) { ... }
```

```go
// service/service.go
package service

type Greeter struct{ store store.Store }

func NewGreeterFactory(s store.Store) *Greeter { return &Greeter{store: s} }
```

2. Declara `NewmanApplication` y la directiva `go:generate` en tu `main`:

```go
// main.go
package main

//go:generate go run github.com/keltam-labs/newman/cmd/newman ./...

func NewmanApplication(g *service.Greeter) error {
	fmt.Println(g.Greet())
	return nil
}

func main() {
	if err := runApp(NewmanApplication); err != nil {
		log.Fatal(err)
	}
}
```

3. Genera y ejecuta:

```sh
go generate ./...
# newman: wrote newman_gen.go (3 modules)
go run .
```

`runApp` y `newmanContainer` no existen hasta que generas; newman tolera esas
referencias mientras analiza el código. Versiona `newman_gen.go` junto al resto
del código y vuelve a ejecutar `go generate` cada vez que cambies un constructor.

## Convenciones

| Elemento | Regla |
|---|---|
| Factory | `func New<Nombre>Factory(deps...) T` o `(T, error)` |
| Singleton | `func New<Nombre>Singleton(deps...) T` o `(T, error)` |
| Scoped | `func New<Nombre>Scoped(deps...) T` o `(T, error)`: uno por scope (ver [Scopes](#scopes-valores-por-petición)) |
| Clave del módulo | El tipo de retorno `T`, exacto (`*Repo`, `Repo` y la interfaz `Store` son claves distintas) |
| Dependencias | Los parámetros del constructor; cada uno recibe el proveedor **por defecto** de su tipo (como máximo uno por tipo) o el que elija `//newman:inject` |
| Instancias con identificador | `//newman:named <id>` encima del constructor: cero o más por tipo (ver [Varias instancias del mismo tipo](#varias-instancias-del-mismo-tipo)) |
| Provider | Un parámetro `newman.Provider[T]` depende de `T`, pero recibe una función que lo resuelve al llamarla (ver [Providers](#providers-resolver-cuando-se-necesita)) |
| Argumentos de runtime | `//newman:arg <parámetro>...` sobre una factory; se recibe con `newman.Provider1[A, T]`, `Provider2` o `Provider3` (ver [Providers con argumentos](#providers-con-argumentos-newmanarg)) |
| Colección | Un parámetro `newman.All[T]` recibe todos los módulos de `T` (ver [Colecciones](#colecciones-newmanall)) |
| Interfaz enlazada | `//newman:bind <Interfaz>...` encima del constructor: provee también la interfaz (ver [Enlazar interfaces](#enlazar-interfaces-newmanbind)) |
| Al arrancar | `//newman:eager` encima de un singleton: `runApp` lo construye antes de llamar a tu aplicación |
| Entry point | `func NewmanApplication(deps...)` o `func NewmanApplication(deps...) error` |
| Valores de un scope | `func NewmanScope(valores...)`, opcional |

Detalles:

- `<Nombre>` no puede estar vacío y debe empezar con mayúscula, dígito o `_`.
  Así `NewsletterFactory` **no** es un constructor (`sletter`), pero
  `NewNewsletterFactory` sí.
- Sólo se consideran funciones de nivel superior, no genéricas y no variádicas.
  Un nombre que sigue la convención con una firma inválida es un **error**, no
  se ignora en silencio.
- Los constructores no exportados (`newClockSingleton`) se permiten sólo en el
  mismo paquete donde se genera `newman_gen.go`.
- Los archivos `_test.go` no se analizan.
- Un archivo `newman.yaml` puede declarar otros nombres de constructor y
  módulos desde structs (ver [newman.yaml](#newmanyaml-reglas-propias)).

## newman.yaml: reglas propias

Las convenciones ponen la vida en el nombre. Cuando un proyecto o un framework
ya tiene sus propios nombres (`NewHTTPClient`, `UsersController`), un
`newman.yaml` declara con reglas qué otras funciones son constructores, qué
structs son módulos y con qué vida, sin tocar newman:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/keltam-labs/newman/main/newman.schema.json
version: 1
rules:
  - funcs: "New*Client"         # NewHTTPClient, NewStripeClient...
    lifetime: singleton
  - structs: "*Service"         # UsersService, OrdersService...
    lifetime: singleton
  - structs: "*Controller"
    packages: "example.com/app/http/..."
    lifetime: auto              # newman la infiere
```

- Cada regla tiene `funcs` o `structs`: un patrón de
  [`path.Match`](https://pkg.go.dev/path#Match) para el nombre de la función
  o del tipo (`*` es cualquier texto, `?` un carácter y `[...]` una clase).
- `packages`, opcional, limita la regla a paquetes: una ruta de importación, un
  patrón (`example.com/app/*`) o una ruta terminada en `/...` para ella y los
  paquetes que tiene debajo.
- `lifetime` es `singleton`, `factory`, `scoped` o `auto` (ver
  [Vida inferida](#vida-inferida-lifetime-auto)).
- Las convenciones siguen activas. Una función o un tipo que coincide con dos
  reglas, o una función que coincide con una regla y una convención, es un
  error (NM602): newman no elige. Una regla que no coincide con nada es un
  aviso (NM603), y un archivo mal escrito (clave desconocida, patrón inválido,
  vida que no existe), un error (NM601) con la línea.
- newman busca `newman.yaml` en el directorio donde corre y en sus padres, hasta
  el que tiene `go.mod`; aplica el primero que encuentra. Con `//go:generate`,
  donde corre es el directorio del paquete.
- [`newman.schema.json`](newman.schema.json) describe el formato: con la línea
  `yaml-language-server` del ejemplo, los editores lo validan y autocompletan.

### Funciones: `funcs`

Una función que coincide con una regla `funcs` es un constructor en todo lo
demás: las mismas firmas, directivas, reemplazos en pruebas
(`newmanReplace(t).HTTPClient(fake)`) y diagnósticos. El patrón empieza con
`New`, y como en las convenciones, después de `New` va una mayúscula, un dígito
o `_`: `New*` no hace constructor a `Newsletter`.

### Módulos desde structs: `structs`

Con una regla `structs` no hace falta escribir constructores: el módulo de un
struct `T` es `*T`, y sus dependencias son **todos sus campos**.

```go
package users

type UsersService struct {
	store   *UsersStore
	db      *sql.DB      `newman:"replica"` // el módulo con ese identificador
	log     *slog.Logger `newman:"-"`       // no se inyecta
}

// Init, si existe, corre una vez asignados los campos.
func (s *UsersService) Init() error {
	s.log = slog.Default()
	return nil
}
```

newman genera su constructor en `newman_structs_gen.go`, en el paquete del
tipo, y desde ahí lo trata como a cualquier otro:

```go
// NewUsersService returns a new UsersService with its fields set. newman generates it
// for the struct module UsersService, and it returns the error of Init.
func NewUsersService(store *UsersStore, db *sql.DB) (*UsersService, error) {
	v := &UsersService{store: store, db: db}
	if err := v.Init(); err != nil {
		return nil, err
	}
	return v, nil
}
```

- Todos los campos se inyectan, también los no exportados y los embebidos,
  salvo los que llevan `newman:"-"`. Un campo `newman:"<id>"` recibe el módulo
  con ese identificador, como `//newman:inject`. Los campos de tipo
  `newman.Provider[T]` y `newman.All[T]` funcionan como los parámetros.
- Si `*T` tiene `Init()` o `Init() error`, el constructor lo llama una vez
  asignados los campos; con error, el constructor devuelve `(*T, error)`. Otro
  `Init` es un error (NM113). Solo cuenta un `Init` declarado en `T`: el que
  viene de un campo embebido es del módulo embebido, que ya lo llamó.
- El constructor se llama `New<Tipo>`, o `new<Tipo>` para un tipo no exportado,
  que entonces solo se usa desde el paquete de `newman_gen.go`. Si el paquete
  ya declara una función con ese nombre, es un error (NM111): borra el
  constructor escrito a mano, o ajusta la regla.
- Sobre el tipo se pueden poner `//newman:named`, `//newman:bind` y
  `//newman:eager`; `//newman:inject` y `//newman:arg` no (usa el tag del
  campo, o escribe una factory para recibir argumentos).
- Una regla que coincide con una interfaz, un alias o un struct genérico es un
  error (NM110).
- newman reescribe `newman_structs_gen.go` en cada paquete escaneado que tiene
  structs módulo, y borra el de los paquetes que ya no tienen ninguno; `-check`
  los compara todos. El código del paquete puede llamar al constructor antes
  de que exista: newman no reporta ese `undefined`.

Ver [examples/structs](examples/structs).

### Vida inferida: `lifetime: auto`

Con `auto`, newman decide la vida de cada módulo de la regla: es **singleton**,
salvo que dependa de algo que necesita un scope (un módulo scoped, un valor de
`NewmanScope` o una factory que dependa de ellos), aunque sea a través de un
`newman.Provider` o de otro módulo `auto`; entonces es **scoped**, uno por
scope. Es lo que hace NestJS con los providers de request: la vida por petición
sube por el grafo, y nadie tiene que marcarla a mano.

```yaml
rules:
  - structs: "*Service"
    lifetime: auto
```

```go
type ConfigService struct{}                       // singleton
type UsersService struct{ cfg *ConfigService }    // singleton
type RequestService struct{ ctx context.Context } // scoped: ctx es de NewmanScope
type AuditService struct{ req *RequestService }   // scoped, por RequestService
```

- Las interfaces de `//newman:bind` de un módulo `auto` tienen su misma vida, y
  un módulo `auto` que queda scoped se cierra como cualquier scoped (también
  con `Close(error)`).
- Lo que no puede depender de algo scoped tampoco puede depender de un módulo
  `auto` que quedó scoped: `NewmanApplication`, un singleton explícito o un
  `//newman:eager` dan error (NM501, NM205) con el camino hasta lo que lo hace
  scoped:

  ```
  main.go:20:24: newman: NewmanApplication cannot depend on context.Context (parameter ctx of main.NewmanScope), which is scoped: there is one per scope, and NewmanApplication outlives every scope (NM501)
  	path: NewmanApplication -> main.NewUsersService -> main.NewRequestService -> main.NewmanScope
  ```

- `auto` nunca elige factory: un valor nuevo en cada resolución se pide
  explícitamente.
- `newman -inspect` muestra la vida que newman eligió, con `"auto": true`.

## Factory vs Singleton

| | Factory | Singleton |
|---|---|---|
| Instancias | Una nueva en cada resolución | Una para todo el proceso |
| Cuándo se construye | Cada vez que se resuelve | En la primera resolución (**lazy**) |
| Concurrencia | — | Thread-safe: construcciones concurrentes esperan a la primera; ya construido, leerlo no toma ningún lock |
| Si el constructor falla | Se devuelve el error | Se devuelve el error y **no se cachea**: el siguiente intento reintenta. Las llamadas que estaban esperando esa construcción reciben el mismo error en vez de reintentar una tras otra |

Hay un tercer alcance, **scoped**: uno por scope (por ejemplo, por petición
HTTP), lazy y compartido dentro del scope como un singleton. Ver
[Scopes](#scopes-valores-por-petición).

Nada se construye al arrancar: cada módulo se construye la primera vez que
alguien lo pide, salvo los singletons marcados con
[`//newman:eager`](#singletons-al-arrancar-newmaneager).
Un singleton que depende de una factory recibe **una** instancia de esa factory
para toda su vida; newman lo avisa con un *warning* (dependencia cautiva):

```
main.go:9:6: newman: warning: singleton main.NewCacheSingleton depends on factory main.NewRequestFactory; it will keep a single *main.Request for its whole life (NM502)
	to get a new one when needed, declare the parameter as newman.Provider[*main.Request]
```

Si el singleton necesita un valor nuevo cada vez, pide un
[`newman.Provider`](#providers-resolver-cuando-se-necesita) de la factory.

## Singletons al arrancar: //newman:eager

Un singleton lazy que falla (la configuración es inválida, la base de datos no
responde) falla en la primera petición que lo usa. Con `//newman:eager`,
`runApp` lo construye **antes** de llamar a `NewmanApplication`, así que el
programa falla al arrancar:

```go
//newman:eager
func NewConfigSingleton() (*Config, error)

//newman:eager
func NewDBSingleton(cfg *Config) (*sql.DB, error)
```

- `runApp` construye los singletons eager en orden de dependencias, aunque
  `NewmanApplication` no los reciba, y devuelve el primer error sin llamar a
  tu aplicación. Los que alcanzó a construir se
  [cierran](#cierre-de-singletons) igual.
- Sólo va sobre singletons: una factory o un módulo scoped no tienen un único
  valor que construir al inicio.
- Sin `NewmanApplication` los construye `newmanStart()`, que llama tu entry
  point (ver [Otro entry point](#otro-entry-point-newmanstart-y-newmanclose)).
  `newmanContainer()` sigue siendo lazy.

## Providers: resolver cuando se necesita

Un parámetro de tipo `newman.Provider[T]` depende de `T`, pero en vez del
valor recibe una función `func() (T, error)` que resuelve el módulo cada vez
que la llamas, según su alcance:

- Si `T` es una **factory**, cada llamada construye un valor nuevo.
- Si `T` es un **singleton**, cada llamada devuelve la misma instancia,
  construida en la primera llamada.

El caso típico es un singleton que necesita objetos por petición:

```go
// Report es una factory: un reporte nuevo, con su propio logger, por petición.
func NewReportFactory(users *user.Repository, log *logging.Logger) *Report

type Handler struct {
	newReport newman.Provider[*Report]
}

func NewHandlerSingleton(newReport newman.Provider[*Report]) *Handler {
	return &Handler{newReport: newReport}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	report, err := h.newReport() // nuevo en cada petición
	...
}
```

Sin el provider, el handler guardaría un solo `*Report` para toda su vida (la
dependencia cautiva de arriba). Con él:

- **No hace falta el container**: el código generado pasa el método del módulo
  (`m.reportFactory`), así que llamar al provider cuesta lo mismo que construir
  el módulo, sin buscar por tipo ni usar reflection.
- **El grafo se valida igual**: si `T` no tiene proveedor, `go generate` falla
  como con cualquier otra dependencia.
- `//newman:inject` también elige instancias con identificador para un
  provider, y `NewmanApplication` también puede recibir providers.

Es la forma recomendada de obtener valores **después** de arrancar: en vez de
pasar `newmanContainer()` a un handler para hacer `newman.Resolve` en cada
petición, pídele un provider. Las dependencias quedan en la firma del
constructor, se validan al generar y no se busca nada por tipo. El
[container](#el-container-en-runtime) queda para lo que no se sabe hasta
ejecutar el programa.

Reglas:

- Un constructor no puede **devolver** un `newman.Provider[T]`: los providers
  los crea newman.
- Un provider cuenta para detectar ciclos: llamarlo desde el constructor que
  lo recibe construiría el ciclo de todas formas.
- En el grafo DOT (`-dot`), las dependencias a través de un provider se
  dibujan con línea discontinua y la etiqueta `Provider`.

## Providers con argumentos: //newman:arg

A veces una factory necesita, además de sus dependencias, un dato que sólo se
conoce en runtime: el usuario de la petición, una página, una región. Marca
esos parámetros con `//newman:arg`, y quien la use recibe un
`newman.Provider1[A, T]` que los toma como argumentos (*assisted injection*):

```go
//newman:arg user
func NewReportFactory(db *sql.DB, user UserID, log *Logger) (*Report, error)

type Handler struct {
	newReport newman.Provider1[UserID, *Report]
}

func NewHandlerSingleton(newReport newman.Provider1[UserID, *Report]) *Handler

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	report, err := h.newReport(userFrom(r)) // db y log los resuelve newman
	...
}
```

- `Provider1[A, T]`, `Provider2[A, B, T]` y `Provider3[A, B, C, T]` son
  `func(A...) (T, error)`. Los argumentos van en el orden de los parámetros del
  constructor y sus tipos tienen que coincidir exactamente; para más de tres,
  agrúpalos en un struct.
- Un módulo con argumentos sólo se recibe con el provider que los toma:
  pedirlo como `*Report` o como `newman.Provider[*Report]` es un error al
  generar, que indica el tipo correcto.
- `//newman:arg` sólo va sobre factories (un singleton o un módulo scoped se
  construyen una vez y no pueden recibir argumentos por llamada). No se
  combina con `//newman:inject` sobre el mismo parámetro ni con
  `//newman:bind`.
- El container guarda el provider, no el módulo:
  `newman.Resolve[newman.Provider1[UserID, *Report]](c)`.
- En pruebas se reemplaza con una función con los mismos argumentos:
  `newmanReplace(t).ReportFactory(func(u UserID) (*Report, error) { ... })`.

## Scopes: valores por petición

Un singleton dura todo el proceso y una factory crea un valor en cada
resolución. Algunos valores no son ni lo uno ni lo otro: la transacción de una
petición, el usuario autenticado o el ID de la petición deben ser **uno por
petición** y compartirse entre todo lo que los usa en esa petición. Para eso
están los scopes:

```go
// Los valores que trae cada scope: los parámetros de NewmanScope.
func NewmanScope(ctx context.Context, r *http.Request) {}

func NewTxScoped(ctx context.Context, db *sql.DB) (*Tx, error)        // una por scope
func NewCurrentUserScoped(r *http.Request, auth *Auth) (*User, error) // uno por scope
func NewUserRepoFactory(tx *Tx) *UserRepo                            // usa la Tx del scope
func NewOrderRepoFactory(tx *Tx) *OrderRepo                          // la misma Tx
func NewCheckoutFactory(users *UserRepo, orders *OrderRepo, u *User) *Checkout
```

newman genera `newmanBeginScope`, con los parámetros de `NewmanScope`, y un
método del scope por cada módulo que vive en él:

```go
func serveCheckout(w http.ResponseWriter, r *http.Request) {
	s := newmanBeginScope(r.Context(), r) // una asignación; todavía no construye nada
	c, err := s.checkoutFactory()         // UserRepo y OrderRepo reciben la misma Tx
	if err == nil {
		err = c.Run(w)
	}
	if err = s.End(err); err != nil { // confirma o revierte la Tx, y la cierra
		log.Print(err)
	}
}
```

- **`New<Nombre>Scoped`**: un valor por scope, construido la primera vez que
  se pide y compartido dentro del scope. Como un singleton, es lazy, seguro
  para usar desde varias goroutines del mismo scope, y un error no se cachea.
- **`NewmanScope`**: cada parámetro es un valor que recibe el scope al empezar
  y que cualquier constructor puede pedir como dependencia. Su cuerpo no se
  usa. Es opcional (sin él, `newmanBeginScope()` no recibe nada) y va en el
  paquete que recibe el archivo generado (el de `NewmanApplication`, o el de
  `-out`). Cada parámetro necesita su propio tipo (`type RequestID string`).
- **Factories en el scope**: una factory que depende de algo scoped, directa o
  indirectamente, también vive en el scope. Sigue creando un valor nuevo en
  cada resolución, pero con los valores scoped de ese scope.
- **Lo que vive más que un scope no puede depender de él**: ni un singleton
  (tampoco a través de una factory o de un `newman.Provider`) ni
  `NewmanApplication`. Es un error al generar, con la ruta completa:

  ```
  main.go:20:24: newman: singleton main.NewCacheSingleton cannot depend on *main.Tx (main.NewTxScoped, scoped), which is scoped: there is one per scope, and singleton main.NewCacheSingleton outlives every scope (NM501)
  	path: main.NewCacheSingleton -> main.NewRepoFactory -> main.NewTxScoped
  	make it scoped too (New<Name>Scoped), or pass the value as an argument to the method that needs it
  ```

- **`End(err)` cierra el scope**: cierra los módulos scoped que se
  construyeron y tienen un método `Close`, dependientes primero. Además de
  `Close() error` y `Close()`, acepta `Close(error) error` y `Close(error)`,
  que reciben `err`: `nil` si el trabajo salió bien. Así una transacción
  decide entre commit y rollback. Corre todos los `Close` aunque alguno falle
  y devuelve `err` junto con sus errores (`*newman.CloseError`). Los valores
  de `NewmanScope` y las factories no se cierran.
- **Costo**: una asignación por scope, con sus valores y un slot lazy por
  módulo scoped. Los módulos se resuelven con llamadas directas, sin mapas ni
  reflection. En el [benchmark](#benchmarks), una petición completa (empezar
  el scope, construir el handler con su transacción y terminarlo) cuesta
  77 ns, frente a 46 ns cableada a mano.
- **En pruebas**, `newmanReplace(t).TxScoped(func() (*Tx, error) { ... })`
  reemplaza un módulo scoped. La función corre una vez por scope, y `End`
  cierra sus valores como los del constructor, así que la prueba puede ver si
  hubo commit o rollback.

El container no tiene los módulos que viven en un scope. Los métodos del
scope no son exportados y se generan en el paquete de `NewmanApplication`
(normalmente `main`): es ese paquete el que empieza el scope y llama al
handler. Usarlos desde un framework en otro paquete queda para más adelante.

## Varias instancias del mismo tipo

Un tipo tiene **como máximo un** constructor por defecto y **cero o más** con
identificador. El identificador se declara con la directiva `//newman:named`,
en el comentario justo encima del constructor (sin línea en blanco, como
`//go:generate`):

```go
func NewDBSingleton(cfg *Config) (*sql.DB, error)          // *sql.DB por defecto

//newman:named replica
func NewReplicaDBSingleton(cfg *Config) (*sql.DB, error)   // *sql.DB "replica"

//newman:named analytics
func NewAnalyticsDBFactory(cfg *Config) (*sql.DB, error)   // *sql.DB "analytics"
```

**Al generar**, un parámetro recibe la instancia por defecto de su tipo, salvo
que el consumidor elija otra con `//newman:inject <parámetro>=<identificador>`.
Sirve en constructores y en `NewmanApplication`; se pueden poner varios pares
en una línea o varias líneas:

```go
//newman:inject read=replica
func NewReportFactory(main *sql.DB, read *sql.DB) *Report   // main: por defecto; read: replica

//newman:inject src=replica dst=analytics
func NewmanApplication(src, dst *sql.DB) error
```

La elección se resuelve al generar: el código generado llama directo al método
del constructor elegido, sin buscar nada en runtime.

Un `newman.Provider` también puede elegir una instancia con
`//newman:inject`. Si la instancia solo se conoce al ejecutar (por ejemplo,
viene de la configuración), usa el [container](#el-container-en-runtime):

```go
replica, err := newman.ResolveNamed[*sql.DB](c, cfg.ReadDB)
newman.MustResolveNamed[*sql.DB](c, "replica")
newman.HasNamed[*sql.DB](c, "analytics")   // true, no construye nada
newman.Names[*sql.DB](c)                   // [analytics replica]
newman.Resolve[*sql.DB](c)                 // sólo la instancia por defecto
```

Reglas:

- El identificador empieza con una letra y sigue con letras, dígitos, `_`, `-`
  o `.` (`replica`, `eu-west`, `db.read`). Distingue mayúsculas.
- Cada par tipo + identificador tiene un solo constructor. El mismo
  identificador puede repetirse en tipos distintos.
- `//newman:named` sólo va sobre constructores; `//newman:inject`, sobre
  constructores y `NewmanApplication`. Los parámetros se nombran por su nombre,
  así que un parámetro sin nombre (`_`) no se puede elegir.
- Factory y singleton funcionan igual con o sin identificador.

Errores que detecta `go generate`:

```
main.go:19:24: newman: no default provider for *main.DB, required by parameter db of main.NewServiceFactory (NM402)
	*main.DB has named providers replica: choose one with //newman:inject db=<name>
	or declare a constructor that returns *main.DB without //newman:named
main.go:22:23: newman: no provider for *main.Cache named "hot", required by parameter c of main.NewWorkerFactory (NM403)
	*main.Cache also has a default provider; remove c from //newman:inject to use it
	declare a constructor that returns *main.Cache with //newman:named hot above it
main.go:10:1: newman: unknown directive //newman:nmed; did you mean //newman:named? (NM201)
main.go:19:1: newman: //newman:named must be in the doc comment of a function or a struct type, right above it (no blank line in between) (NM203)
main.go:26:1: newman: //newman:inject refers to parameter x; constructor main.NewEFactory has parameters a (NM204)
```

También: identificadores duplicados o inválidos, directivas mal formadas,
`// newman:named` con espacio (Go no lo trata como directiva) y directivas
sobre funciones que no son constructores.

## Colecciones: newman.All

Un parámetro `newman.All[T]` recibe **todos** los módulos de tipo `T`: el
módulo por defecto, si hay, y después los que tienen identificador, ordenados
por identificador. Sirve para rutas, health checks, middlewares o plugins que
cada paquete declara por su cuenta:

```go
//newman:named users
func NewUsersRouteSingleton(svc *user.Service) Route

//newman:named orders
func NewOrdersRouteSingleton(svc *order.Service) Route

func NewRouterSingleton(routes newman.All[Route]) *Router   // [orders, users]
```

- `newman.All[T]` es un `[]T`: se recorre, se indexa y se le pide `len` como
  a cualquier slice.
- Cada elemento se obtiene como si se recibiera solo: una factory construye un
  valor nuevo y un singleton da su instancia. Los módulos que agrega
  [`//newman:bind`](#enlazar-interfaces-newmanbind) también cuentan, así que
  `All[Store]` incluye los stores que devuelven un tipo concreto.
- Si ningún módulo provee `T`, la colección queda vacía y newman lo avisa con
  un *warning*. Si un singleton recibe una colección con factories, el aviso
  de dependencia cautiva lo dice.
- `newman.Provider[newman.All[T]]` vuelve a reunir los módulos en cada
  llamada, y `newman.Resolve[newman.All[T]](c)` funciona en el container si
  algún constructor o `NewmanApplication` recibe `newman.All[T]`
  (directamente o como `newman.Provider[newman.All[T]]`); si nadie la pide,
  `Resolve` devuelve `ErrNotRegistered`.
- Una colección con un módulo scoped vive en el scope, como cualquier factory
  que dependa de él.
- No admite `//newman:inject` (no hay un módulo que elegir), un constructor no
  puede devolver un `newman.All`, y un módulo con
  [argumentos](#providers-con-argumentos-newmanarg) no puede estar en una
  colección.

## Enlazar interfaces: //newman:bind

La clave de un módulo es su tipo exacto: si un consumidor pide `Store`, algún
constructor tiene que proveer `Store`. Con `//newman:bind`, un constructor que
devuelve el tipo concreto provee **también** la interfaz:

```go
//newman:bind Store
//newman:bind io.Closer
func NewSQLStoreSingleton(db *sql.DB) *SQLStore

func NewServiceFactory(s Store) *Service   // recibe el mismo *SQLStore
```

- La interfaz se escribe como en el archivo del constructor (`Store`,
  `io.Closer`, `repo.Reader[User]` sin espacios), y el tipo devuelto tiene que
  implementarla; si no, el error dice qué método falta. Se pueden poner varias
  en una línea o en varias líneas.
- El módulo de la interfaz tiene el alcance y el identificador del
  constructor y entrega su valor: para un singleton, `*SQLStore`, `Store` e
  `io.Closer` son la misma instancia, que se cierra una sola vez.
- En el container queda registrado con su propio tipo
  (`newman.Resolve[Store](c)`) y en pruebas se reemplaza por separado:
  `newmanReplace(t).SQLStoreSingletonAsStore(fake)`. Reemplazar
  `SQLStoreSingleton` también llega a quienes piden `Store`.
- Si un consumidor pide una interfaz que nadie provee, el error sugiere la
  directiva: `add //newman:bind Store above it`.

## Entry point: NewmanApplication y runApp

newman genera `runApp` en el paquete donde está declarado `NewmanApplication`.
Su parámetro tiene exactamente la firma de tu función, así que se usa como
`runApp(NewmanApplication)`:

```go
func NewmanApplication(srv *http.Server, report *service.Report) error

// generado:
func runApp(app func(*http.Server, *service.Report) error) error
```

`runApp` llama directamente a los métodos tipados de cada módulo (**sin
reflection**), devuelve el primer error de construcción y, si tu función
devuelve `error`, también ese error. En tests puedes pasar cualquier función
con la misma firma:

```go
err := runApp(func(srv *http.Server, r *service.Report) error {
	// srv y r vienen completamente construidos
	return nil
})
```

Antes de resolver los parámetros construye los singletons marcados con
[`//newman:eager`](#singletons-al-arrancar-newmaneager), y antes de devolver
[cierra los singletons](#cierre-de-singletons) que tengan un método `Close`.

### Otro entry point: newmanStart y newmanClose

Un programa puede arrancar por otro lado, como el `serve` que genera netman
para atender cada petición en un scope. Si no hay `NewmanApplication` pero sí
`NewmanScope`, newman escribe `newman_gen.go` junto a `NewmanScope` y, en lugar
de `runApp`, declara dos funciones para ese entry point:

```go
// generado:
func newmanStart() error // construye los singletons eager; devuelve el primer error
func newmanClose() error // cierra los singletons con Close; no hace nada si no hay

func serve() error {
	if err := newmanStart(); err != nil {
		return err
	}
	defer newmanClose()
	// ... newmanBeginScope(ctx, r) por petición
}
```

Las dos existen siempre en ese caso, aunque no haya singletons eager ni que
cerrar, para que el entry point las llame sin saberlo.

## Cierre de singletons

Si el tipo de un singleton tiene `Close() error` (como `io.Closer`) o `Close()`,
newman lo cierra por ti cuando `runApp` termina, aunque haya fallado una
construcción o tu función haya devuelto un error:

```go
func NewDBSingleton(cfg *Config) (*sql.DB, error)       // *sql.DB tiene Close() error
func NewServerSingleton(h *Handler) *http.Server        // *http.Server también

func NewmanApplication(srv *http.Server) error {
	return srv.ListenAndServe() // sin defer db.Close() ni srv.Close()
}
```

- **Orden inverso de dependencias**: primero el servidor, después la base de
  datos que usa.
- **Solo lo que se construyó**: un singleton que nadie pidió no se construye
  para cerrarlo.
- **Los errores no se pierden**: cada `Close` corre aunque otro falle, y sus
  errores se suman al resultado de `runApp` con `errors.Join`, envueltos en
  `*newman.CloseError`, que dice qué constructor creó el valor.
- **Después del cierre** se vacían los singletons cerrados y los que dependen
  de ellos, para que nadie reciba un valor cerrado: la siguiente resolución
  (por ejemplo, otro `runApp` en un test) los construye de nuevo. Los demás
  singletons siguen en caché.
- **Las factories no se cierran**: cada valor es de quien lo recibe.
- Si un tipo tiene un `Close` con otra firma (`Close(ctx)`, `Close() int`),
  newman no lo llama.
- **Solo el `Close` propio del tipo**: uno que viene de un campo embebido
  (`type Store struct{ *sql.DB }`) cierra el valor embebido, que suele ser otro
  módulo que newman ya cierra. Si el tipo debe cerrarlo, declara su propio
  `Close` que llame al del campo.

Si solo usas el container, llama tú a `newmanClose()` (generado) al terminar.
No debe correr mientras se resuelven módulos. Sin `NewmanApplication` lo llama
[tu entry point](#otro-entry-point-newmanstart-y-newmanclose).

Si ya cerrabas a mano en `NewmanApplication`, quita ese cierre: un segundo
`Close` puede devolver error según el tipo (`*os.File`, por ejemplo).

## Reemplazar módulos en pruebas

En un test del paquete de `NewmanApplication`, `newmanReplace(t)` (generado)
reemplaza cualquier módulo hasta que el test termina, sin tocar los
constructores. Cada método toma como nombre base el del constructor sin
`New`. Para los enlaces de `//newman:bind`, el nombre base incluye al final
`As<Interfaz>`:

```go
func TestReport(t *testing.T) {
	newmanReplace(t).DBSingleton(fakeDB{"users": {"test"}})          // singleton: un valor
	newmanReplace(t).ReplicaDBSingleton(fakeDB{"orders": {"#1"}})    // con identificador
	newmanReplace(t).ClockFactory(func() (Clock, error) {            // factory: una función
		return fixedClock{}, nil
	})

	err := runApp(func(srv *http.Server, r *service.Report) error {
		// r se construyó con los reemplazos
		return nil
	})
	...
}
```

Si varios módulos tienen el mismo nombre base, newman añade un prefijo.
Para constructores en `<módulo Go>/internal/<feature>/` en las capas
`domain`, `usecase`, `data`, `data/datasource` o `api`, el prefijo es el
nombre del directorio de la feature en PascalCase. Por ejemplo,
`orders/usecase.NewCreateOrderUseCase` y
`returns/usecase.NewCreateOrderUseCase` se reemplazan con
`OrdersCreateOrderUseCase` y `ReturnsCreateOrderUseCase`. En los demás
paquetes se usa el nombre declarado del paquete. Newman reserva los nombres
que se conservan y resuelve las colisiones restantes con sufijos numéricos
en orden estable. La misma asignación se usa en los nombres internos del
código generado.

- **Llega a todas partes**: `runApp`, los providers, el container y cualquier
  módulo que dependa del reemplazado, también una factory que otra escribía
  en línea.
- **Los dependientes se reconstruyen**: los singletons ya construidos que
  guardaban el valor anterior se descartan (y se cierran, si tienen `Close`),
  así que se construyen de nuevo con el reemplazo.
- **El reemplazo es del test**: newman nunca lo cierra, ni al terminar
  `runApp`, así que sirve para varios `runApp` del mismo test. Si el módulo
  real ya estaba construido, lo cierra al reemplazarlo.
- **Se restaura solo**: con `t.Cleanup`, al terminar el test (o el subtest)
  vuelven los módulos reales.
- **Directivas**: una factory con [argumentos](#providers-con-argumentos-newmanarg)
  se reemplaza con una función que los recibe, y la interfaz de un
  [`//newman:bind`](#enlazar-interfaces-newmanbind) tiene su propio método
  (`SQLStoreSingletonAsStore`). Una [colección](#colecciones-newmanall) no:
  se reemplazan sus módulos.
- **Sin costo en producción**: un singleton reemplazado se guarda en su slot
  lazy, así que leerlo cuesta lo mismo; una factory revisa un puntero que fuera
  de los tests es `nil`. El código generado no importa `testing`: acepta
  cualquier valor con `Cleanup` y `Errorf`, como `*testing.T`.

Reemplaza antes de resolver, y no en tests con `t.Parallel()`: los módulos son
del paquete y los comparten todos sus tests.

## Errores detectados en generación

Todos los errores se acumulan (no sólo el primero), se ordenan por posición y
se imprimen con el formato del compilador de Go; `go generate` termina con
código 1.

Cada diagnóstico termina con un **código estable**, como `(NM401)`, que no
cambia de significado entre versiones. [doc/diagnostics.md](doc/diagnostics.md)
explica cada uno: por qué es un problema y cómo corregirlo. Lo mismo, sin salir
de la terminal:

```sh
newman -explain NM401
```

Para herramientas y agentes, `-json` entrega el resultado en JSON (ver
[CLI](#cli)).

**Dependencia circular** (con la ruta completa del ciclo):

```
c/c.go:9:6: newman: circular dependency detected (NM405)
	   *c.C (c.NewCSingleton, singleton)
	-> c.Pinger (main.NewPingerFactory, factory)
	-> *a.A (a.NewASingleton, singleton)
	-> *b.B (b.NewBFactory, factory)
	-> *c.C (c.NewCSingleton, singleton)
```

**Proveedor faltante**, con sugerencias (implementaciones de la interfaz,
confusión entre `T` y `*T`):

```
main.go:17:24: newman: no provider for main.Store, required by parameter s of main.NewServiceFactory (NM401)
	hint: main.NewSQLStoreSingleton provides *main.SQLStore, which implements main.Store; add //newman:bind Store above it
	declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns main.Store, or make it a module with a rule of newman.yaml
main.go:17:33: newman: no provider for *main.Config, required by parameter c of main.NewServiceFactory (NM401)
	hint: main.NewConfigSingleton provides main.Config; did you mean that type?
	declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns *main.Config, or make it a module with a rule of newman.yaml
```

**Proveedores duplicados**:

```
main.go:5:6: newman: multiple providers for *main.DB; a type must have at most one default constructor; give the others an identifier with //newman:named <name> (NM404)
	main.NewDBSingleton at main.go:5:6
	main.NewDatabaseFactory at main.go:7:6
```

**Firmas inválidas**:

```
main.go:5:6: newman: constructor main.NewVariadicFactory must not be variadic (NM104)
main.go:7:6: newman: constructor main.NewGenericSingleton must not be generic (NM104)
main.go:11:6: newman: constructor main.NewTwoValuesSingleton must return T or (T, error); it returns (*main.T, *main.T) (NM101)
main.go:20:6: newman: NewmanApplication must return nothing or error; it returns int (NM105)
```

**Scopes**: un singleton o `NewmanApplication` que depende de algo scoped (ver
[Scopes](#scopes-valores-por-petición)), y un `NewmanScope` inválido:

```
main.go:14:6: newman: NewmanScope must return nothing; it returns int (NM106)
main.go:14:21: newman: parameters a and b of NewmanScope have the same type context.Context; give each value its own type (type RequestID string) (NM106)
```

**Directivas y tipos de newman**: `//newman:eager` fuera de un singleton,
`//newman:arg` fuera de una factory o con un parámetro que no existe,
`//newman:bind` con algo que no es una interfaz o que el constructor no
implementa, un módulo con argumentos pedido sin su provider, una colección con
`//newman:inject` y constructores que devuelven un provider o un `newman.All`:

```
main.go:18:20: newman: parameter r of main.NewASingleton cannot receive *main.Report (main.NewReportFactory, factory): its constructor takes arguments (main.ID) (NM407)
	declare it as newman.Provider1[main.ID, *main.Report] and call it with them
main.go:25:1: newman: //newman:bind Putter: main.NewESingleton returns main.T, which does not implement main.Putter (NM208)
	missing method Put
main.go:59:35: newman: warning: newman.All[main.Plugin] is empty: no module provides main.Plugin (NM408)
```

Otros: constructores o tipos no exportados de otros paquetes (también un
campo o un método no exportado de un tipo sin nombre, como `struct{ f int }`),
constructores o tipos de un paquete `internal` que el paquete del archivo
generado no puede importar, constructores en otro paquete `main`, más de un
`NewmanApplication` o `NewmanScope`, identificadores reservados (`runApp`,
`newmanContainer`, `newmanClose`, `newmanReplace`, `newmanReplacer`,
`newmanReplacements`, `newmanModules`, `newmanInstance`, `newmanBeginScope`,
`newmanScope`) declarados por el usuario, un tipo del paquete llamado como una
variable del código generado justo donde esa variable lo ocultaría (`m`, `s`,
`out`, `err`, `r`, `v`, `p0`, `a0`…), y cualquier error de compilación propio
del código analizado.

## Errores en tiempo de ejecución

Los constructores que devuelven `(T, error)` propagan su error envuelto en
`*newman.BuildError`, que indica qué constructor falló:

```go
if err := runApp(NewmanApplication); err != nil {
	var be *newman.BuildError
	if errors.As(err, &be) {
		log.Printf("falló %s: %v", be.Constructor, be.Err) // falló database.NewDBSingleton: unsupported DSN
	}
}
```

`errors.Is(err, causaOriginal)` también funciona porque `BuildError`
implementa `Unwrap`.

Los errores de `Close` al terminar `runApp` llegan igual, como
`*newman.CloseError{Constructor, Err}` (ver
[Cierre de singletons](#cierre-de-singletons)).

## CLI

```
newman [flags] [packages]

  -out file   archivo de salida (por defecto: newman_gen.go junto a NewmanApplication
              o, si no hay, junto a NewmanScope)
  -tags list  build tags adicionales, separados por comas (se suman a los de GOFLAGS)
  -dot file   escribe además el grafo en formato Graphviz DOT
  -dry-run    imprime el código generado en stdout en lugar de escribirlo
  -check      no escribe nada (no admite -dot); termina con código 1 si newman_gen.go o un
              newman_structs_gen.go falta, no coincide con lo que newman
              generaría o ya no debería existir (para CI)
  -json       escribe el resultado en JSON en stdout, en lugar de texto en stderr
  -inspect    como -json, y además describe el programa: sus módulos, sus
              dependencias y cómo los alcanza el código generado
  -explain NM401
              muestra la documentación de un código de diagnóstico y termina
```

En CI, `go run github.com/keltam-labs/newman/cmd/newman -check ./...` detecta un
`newman_gen.go` que alguien olvidó regenerar:

```
newman: newman_gen.go is out of date; run go generate
```

- `packages` son patrones de `go list` (`./...`, `./cmd/api`, ...); por defecto `.`.
- Antes de escribir, newman hace type-check de tus paquetes con los archivos
  generados en su lugar, como los verá el build: un mal uso de lo generado en
  tu código (por ejemplo, `runApp` con otra función, o el constructor de un
  struct que no existe) sale como NM001, y un error dentro del código generado,
  como NM901. Un archivo que ya tiene lo que newman generaría no se reescribe
  (su fecha no cambia), y los demás se reemplazan enteros.
- Con `-json` la salida es un objeto con el mismo código de salida que el
  texto. Las rutas son absolutas, y cada diagnóstico trae su código y el
  enlace a su documentación. `output` describe el archivo generado, y su
  `status` es `written`, `up-to-date`, `out-of-date` o `missing`. Si hay
  módulos desde structs, `output.files` lista los `newman_structs_gen.go` cuyo
  estado no es `up-to-date`: además `removed` (ya no tenía structs módulo y se
  borró) o `stale` (con `-check`, existe y ya no debería). Un cambio que
  pueda romper a quien lo lee incrementa `version`. No se combina con
  `-dry-run`, que también escribe en stdout.

  ```json
  {
    "version": 1,
    "ok": false,
    "diagnostics": [
      {
        "file": "/home/ana/app/main.go",
        "line": 17,
        "column": 33,
        "severity": "error",
        "code": "NM401",
        "message": "no provider for *main.Config, required by parameter c of main.NewServiceFactory",
        "details": [
          "hint: main.NewConfigSingleton provides main.Config; did you mean that type?",
          "declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns *main.Config, or make it a module with a rule of newman.yaml"
        ],
        "doc": "https://github.com/keltam-labs/newman/blob/main/doc/diagnostics.md#nm401"
      }
    ]
  }
  ```

- Con `NewmanApplication`, `-out` tiene que estar en su paquete, porque ahí va
  `runApp` (NM005). Sin `NewmanApplication`, el archivo va junto a
  `NewmanScope`, o en `-out`, que debe estar dentro de uno de los paquetes
  analizados (y en el de `NewmanScope`, si lo hay). Si no hay ninguno de los
  dos, `-out` es obligatorio (NM003). Entonces se genera todo menos `runApp`:
  el container, `newmanReplace`, `newmanStart`, `newmanClose` y, si hay
  scopes, `newmanBeginScope`.
- Con `-inspect`, el JSON trae además `program`: el paquete de salida,
  `NewmanApplication` y `NewmanScope` con sus parámetros, y los módulos en orden
  de inicialización (las dependencias primero; el `id` de un módulo es su
  posición). De cada módulo dice su tipo con la ruta completa del paquete, su
  identificador, de dónde sale (`constructor`, `input`, `bound`,
  `collection`), su vida (`singleton`, `factory`, `scoped`), si vive en un
  scope, si es eager o newman lo cierra, su constructor y posición, los tipos
  de sus `//newman:arg`, sus dependencias (con el parámetro, el `id` del
  módulo y si llega como valor, provider o argumento), y cómo alcanzarlo desde
  el paquete de salida: `newmanInstance.<method>()`, o `s.<method>()` sobre el
  scope de `newmanBeginScope`, con los argumentos si los tiene; un valor de
  `NewmanScope` es el campo `field` del scope. `replacer` es su método de
  `newmanReplace(t)`. `start` y `close` nombran `newmanStart` y
  `newmanClose` cuando existen. Así un agente entiende la aplicación con una sola
  llamada, y otra herramienta puede generar código que use los módulos.
  Escribe el archivo como sin `-inspect`; para no escribir nada, combínalo con
  `-check`.
- Visualizar el grafo: `newman -dot graph.dot ./... && dot -Tsvg graph.dot > graph.svg`
  (singletons en caja gruesa, factories en caja discontinua, módulos scoped
  en caja redondeada, colecciones `newman.All` en caja 3D, valores de
  `NewmanScope` en óvalo, `NewmanApplication` en doble octágono; las aristas a
  través de un provider van discontinuas con la etiqueta `Provider` y las de
  `//newman:bind`, punteadas con la etiqueta `bind`).

## El código generado

Extracto de [examples/basic/newman_gen.go](examples/basic/newman_gen.go):

```go
// Code generated by newman. DO NOT EDIT.

package main

type newmanModules struct {
	configSingletonLazy         newman.Lazy[*Config]
	loggerSingletonLazy         newman.Lazy[Logger]
	userRepositorySingletonLazy newman.Lazy[*UserRepository]
	// nil fuera de los tests; ver newmanReplace
	replacements  *newmanReplacements
	containerOnce sync.Once
	container     *newman.Container
}

// Su valor cero ya sirve: runApp no reserva memoria ni sincroniza nada.
var newmanInstance newmanModules

// Sólo newmanContainer() crea el container.
func (m *newmanModules) setup() *newman.Container {
	m.containerOnce.Do(func() { m.container = newman.NewLazyContainer(m.register) }) // register corre en la primera búsqueda
	return m.container
}

func (m *newmanModules) register(*newman.Container) {
	newman.Bind[*Config](m.container, newman.ScopeSingleton, m.configSingleton)
	newman.Bind[*UserService](m.container, newman.ScopeFactory, m.userServiceFactory)
	// ...
}

func runApp(app func(*UserService, Logger) error) error {
	m := &newmanInstance
	p0, err := m.userServiceFactory()
	if err != nil {
		return err
	}
	p1, err := m.loggerSingleton()
	if err != nil {
		return err
	}
	return app(p0, p1)
}

// singleton: lazy y cacheado
func (m *newmanModules) userRepositorySingleton() (*UserRepository, error) {
	return m.userRepositorySingletonLazy.Get(m.buildUserRepositorySingleton)
}

// factory: se construye en cada llamada
func (m *newmanModules) userServiceFactory() (out *UserService, err error) {
	if p0 := m.replacements; p0 != nil {
		if p0.userServiceFactory != nil {
			return p0.userServiceFactory()
		}
	}
	p0, err := m.userRepositorySingleton()
	if err != nil {
		return out, err
	}
	p1, err := m.loggerSingleton()
	if err != nil {
		return out, err
	}
	return NewUserServiceFactory(p0, p1), nil
}
```

- Un "módulo" es un método por constructor; las dependencias entre módulos
  son llamadas directas entre métodos.
- Una factory escribe en línea los constructores de las factories de las que
  depende, hasta 16 llamadas, y lee cada singleton una sola vez por
  resolución. El orden en que corren los constructores es el mismo que con
  llamadas entre métodos; pasado ese tope, llama al método de la dependencia
  para que el código no crezca sin control. Mientras haya
  [módulos reemplazados](#reemplazar-módulos-en-pruebas) llama a los métodos,
  para que los reemplazos lleguen a todas partes.
- Un módulo de [`//newman:bind`](#enlazar-interfaces-newmanbind) es un método
  más (`sqlStoreSingletonAsStore`) que devuelve el valor del módulo del
  constructor; una [colección](#colecciones-newmanall) es un método
  (`allRoute`) que llama al de cada módulo; y una factory con
  [argumentos](#providers-con-argumentos-newmanarg) es un método que los
  recibe (`reportFactory(a0 UserID)`), que es lo que recibe su provider.
- Los módulos que viven en un scope son métodos de `*newmanScope`, que guarda
  los valores de `NewmanScope` y un `newman.Lazy` por módulo scoped; llegan a
  los demás módulos a través de `newmanInstance`.
- La salida es determinista (orden topológico estable) y pasa por `gofmt`.
- Los imports se renombran si chocan entre sí, con identificadores de tu
  paquete o con variables del código generado (p. ej. `http2 "net/http"`
  cuando también importas un paquete propio llamado `http`).
- Si dos constructores tienen el mismo nombre en paquetes distintos
  (`user.NewRepositorySingleton`, `order.NewRepositorySingleton`), los métodos
  se prefijan con el paquete: `userRepositorySingleton`, `orderRepositorySingleton`.
- newman deja fuera del análisis los archivos que generó (los reconoce por la
  primera línea): un `newman_gen.go` desactualizado nunca impide regenerar.

## El container en runtime

`runApp` y los providers cablean la aplicación entera sin buscar nada en
runtime. El container (`*newman.Container`) es para lo que **no se sabe al
generar**:

| Necesidad | Cómo |
|---|---|
| Elegir una instancia según la configuración, el tenant o la región | `newman.ResolveNamed[T](c, cfg.Region)` |
| Saber qué hay registrado y con qué alcance (diagnóstico, health checks) | `Has`, `ScopeOf`, `Names`, `c.Types()` |
| Pruebas o código fuera del grafo que necesitan un módulo suelto | `newman.Resolve[T](c)` |
| Integrarse con un framework que pide dependencias por tipo | `newman.Resolve[T](c)` |
| Usar el runtime sin el generador | [Registro a mano](#sin-el-generador) |

Para todo lo demás, prefiere un parámetro del constructor o un
[`newman.Provider`](#providers-resolver-cuando-se-necesita): las dependencias se
validan al generar y no hay búsqueda por tipo.

**No cuesta nada si no lo usas.** Si tu programa nunca llama a
`newmanContainer()`, el linker elimina el container y `Resolve` del binario.

### Desde el código generado

`newmanContainer()` (generado) devuelve un `*newman.Container` con todos los
módulos. Todo es lazy:

- El container se crea en la primera llamada (`sync.Once`).
- Los módulos se registran en la primera búsqueda (`Resolve`, `Has`,
  `Names`…). Un programa que solo usa `runApp` nunca los registra, y
  obtener el container al arrancar para pasarlo a otro paquete tampoco
  registra nada.
- Cada módulo se construye recién cuando se resuelve.

```go
c := newmanContainer()

db := newman.MustResolveNamed[database.DB](c, cfg.Region) // instancia elegida en runtime
svc, err := newman.Resolve[*service.Report](c)            // interfaces: usa el tipo de la interfaz

newman.Has[*service.Report](c)     // true, no construye nada
newman.ScopeOf[*service.Report](c) // newman.ScopeFactory, true
newman.Names[database.DB](c)       // ["replica"]: los identificadores, ordenados
```

`Resolve` usa reflection **sólo** para buscar el tipo en el mapa
(`reflect.TypeFor[T]()`); el proveedor se invoca como función tipada
`func() (T, error)`. Los módulos resueltos por `Resolve`, por `runApp` y por los
providers son los mismos: un singleton es la misma instancia por todos los
caminos. Después de registrar los módulos, las búsquedas no toman ningún lock,
así que escalan con los núcleos.

Si el tipo no está registrado, el error envuelve `newman.ErrNotRegistered`:

```go
if errors.Is(err, newman.ErrNotRegistered) { ... }
```

### Sin el generador

El runtime también se usa solo, registrando los módulos a mano:

```go
c := newman.NewContainer()

newman.RegisterSingleton[Database](c, newman.Infallible(NewPostgresDB)) // func() Database
newman.RegisterFactory(c, func() (*Session, error) { return NewSession() })

db, err := newman.Resolve[Database](c)
```

### API

| Función | Descripción |
|---|---|
| `NewContainer()` | Container vacío, seguro para uso concurrente |
| `NewLazyContainer(func(*Container))` | Container que registra sus módulos con esa función justo antes de su primera búsqueda (lo usa el código generado) |
| `RegisterFactory[T](c, func() (T, error))` | Registra una factory |
| `RegisterSingleton[T](c, func() (T, error))` | Registra un singleton lazy |
| `Bind[T](c, scope, func() (T, error))` | Registra tal cual, sin cache (lo usa el código generado) |
| `Infallible(func() T)` | Adapta un constructor sin error |
| `Resolve[T](c)` / `MustResolve[T](c)` | Resuelve la instancia por defecto de un tipo |
| `Has[T](c)` / `ScopeOf[T](c)` / `c.Types()` | Introspección sin construir nada |
| `RegisterFactoryNamed[T](c, id, fn)` / `RegisterSingletonNamed[T](c, id, fn)` / `BindNamed[T](c, id, scope, fn)` | Igual, para una instancia con identificador |
| `ResolveNamed[T](c, id)` / `MustResolveNamed[T](c, id)` | Resuelve una instancia con identificador |
| `HasNamed[T](c, id)` / `ScopeOfNamed[T](c, id)` / `Names[T](c)` | Introspección de las instancias con identificador |
| `Lazy[T]` | Holder lazy thread-safe que no cachea errores; `Reset` lo vacía y `Set` le pone un valor (los usan el cierre y los reemplazos generados) |
| `BuildError` / `CloseError` | Error de un constructor o de un `Close`, con el constructor que lo causó |

Registrar dos veces la instancia por defecto de un tipo, o dos veces el mismo
identificador de un tipo, provoca `panic`.

## Reglas y limitaciones

- **Un proveedor por defecto por tipo exacto**, más los que tengan
  identificador. No hay *auto-binding* de interfaces: si un consumidor pide
  `Store`, algún constructor debe devolver `Store` o declararlo con
  `//newman:bind Store`. Los hints de error te dicen qué implementación existe.
- Para dos valores del mismo tipo (p. ej. dos `string` o dos `*sql.DB`), usa
  identificadores (`//newman:named`) o tipos distintos (`type DSN string`).
- Sin constructores genéricos ni variádicos.
- Un constructor no puede devolver un `newman.Provider[T]` (ni
  `Provider1`…`Provider3`) ni un `newman.All[T]`.
- `//newman:arg` admite hasta tres parámetros, y `//newman:bind`, interfaces
  escritas sin espacios.
- newman solo llama a `Close() error` o `Close()` de los singletons, y además
  a `Close(error) error` o `Close(error)` de los módulos scoped; un cierre con
  otra forma (con un `context.Context`, por ejemplo) lo haces tú.
- `NewmanScope` va en el paquete que recibe el archivo generado (el de
  `NewmanApplication`, o el de `-out`), y sus parámetros tienen tipos
  distintos entre sí.
- `runApp` y `newmanContainer` son no exportados y viven en el paquete de
  `NewmanApplication` (normalmente `main`). Los otros paquetes reciben sus
  dependencias, o un `newman.Provider`, como parámetros del constructor; si
  alguno necesita el container, pásalo como argumento.
- Si una construcción entra en pánico, el pánico se propaga; un singleton que
  entra en pánico se reintenta en la siguiente resolución.
- Reservado: los identificadores `runApp`, `newmanStart`,
  `newmanContainer`, `newmanClose`, `newmanReplace`, `newmanReplacer`,
  `newmanReplacements`, `newmanModules`, `newmanInstance`, `newmanBeginScope`
  y `newmanScope` en el paquete de salida.

## Arquitectura

```
newman/                 runtime (sólo stdlib): Container, Lazy[T], Bind, Resolve[T], Provider[T], Provider1..3, All[T], BuildError, CloseError
cmd/newman/             CLI usada desde //go:generate
internal/config/        lee newman.yaml (go.yaml.in/yaml/v3): reglas de constructores
internal/analysis/      paso 1: go/packages + go/types → constructores, NewmanApplication y NewmanScope
internal/depgraph/      paso 2: DAG con github.com/dominikbraun/graph (PreventCycles,
                        ShortestPath para reconstruir ciclos, StableTopologicalSort) y
                        el grafo en DOT, escrito en un orden fijo
internal/codegen/       paso 3: genera newman_gen.go (módulos, container, runApp, scope) y
                        los newman_structs_gen.go de los módulos desde structs + gofmt
gen/                    API pública: orquesta los tres pasos, elige el paquete de salida
                        y verifica que el resultado compila
internal/diag/          diagnósticos estilo compilador, con sus códigos y su documentación
examples/               ejemplos ejecutables
```

## Ejemplos y pruebas

- [examples/basic](examples/basic): un paquete, interfaz, singletons, factory, `Resolve`.
- [examples/multipkg](examples/multipkg): varios paquetes, constructores con
  error, choque de nombres de paquetes (`transport/http` vs `net/http`),
  constructores con el mismo nombre, laziness observable y una segunda base de
  datos con identificador (`replica`) que usa el repositorio de órdenes y un
  handler singleton que crea un reporte por petición con un `newman.Provider`.
- [examples/structs](examples/structs): un `newman.yaml` con reglas `structs` y
  `funcs`; store, servicio y controller escritos como structs, sin
  constructores, con `Init` y un campo excluido con `newman:"-"`, y un
  reemplazo en pruebas.
- [gen/testdata](gen/testdata): un fixture por
  caso de error (ciclo, auto-ciclo, faltante, duplicado, firmas inválidas,
  no exportados, dos aplicaciones, identificadores reservados, archivo generado
  obsoleto, colisiones de imports, dependencia cautiva, instancias con
  identificador, directivas mal escritas, providers, factories en línea,
  cierre, reemplazos, scopes, singletons eager, interfaces enlazadas,
  providers con argumentos y colecciones).

```sh
go generate ./examples/...     # regenera los ejemplos
go run ./examples/structs
go run ./examples/multipkg
APP_DSN=invalid go run ./examples/multipkg   # newman: config.NewConfigSingleton: APP_DSN is invalid

go test ./...                  # incluye un test que falla si los newman_gen.go están desactualizados
go test ./gen -update   # reescribe los newman_gen.go de los ejemplos y los .golden de los fixtures
go test ./internal/diag -update        # reescribe doc/diagnostics.md desde internal/diag/codes.go
GOTOOLCHAIN=go1.27.4 go test ./...     # la misma suite con otra versión de Go; al salir una, sube golang.org/x/tools
```

Las pruebas del generador cargan cada fixture con `go/packages`, generan el
código y lo vuelven a type-checkear mediante *overlays*, de modo que se
verifica que el código generado compila sin escribir nada en disco. Además
comparan el código, los avisos, los diagnósticos y la salida de `-inspect` de
cada fixture con sus archivos `.golden`: cualquier cambio de la salida, buscado
o no, aparece en el diff del commit. Cada código de diagnóstico tiene que
aparecer en algún test.

Si trabajas en newman con un agente, [AGENTS.md](AGENTS.md) resume estas
reglas.

## Benchmarks

```sh
go run ./bench          # mide, compara con la ejecución anterior y guarda el historial
open bench/index.html   # gráficos del cambio y del historial de cada benchmark
```

Mide el runtime (`Lazy`, `Resolve`, registro) y un grafo con forma de servicio
real (10 constructores) cableado con código generado, frente al mismo grafo
cableado a mano y con wire, dig, fx y samber/do. Cada ejecución se compara con
la anterior (mediana y prueba U de Mann-Whitney) y se guarda en
`bench/results/`. Detalles, opciones y las diferencias de semántica entre
librerías en [bench/README.md](bench/README.md).

Mediana por operación en un Apple M5 Pro (Go 1.26):

| | newman | a mano | wire | samber/do | dig | fx |
|---|---|---|---|---|---|---|
| Arranque en frío | 181 ns | 130 ns | 90 ns | 17 µs | 39 µs | 87 µs |
| Por petición | 78 ns² | 76 ns | 52 ns¹ | 3.9 µs | — | — |
| Petición con scope³ | 77 ns | 46 ns | — | — | — | — |
| Resolver un singleton | 8.1 ns | — | — | 138 ns | 637 ns | — |
| Resolver un singleton, 18 núcleos | 0.63 ns | — | — | 231 ns | 256 ns | — |

¹ wire comparte los servicios por petición entre sus consumidores, así que
construye menos objetos. dig y fx no tienen factories.
² Con un `newman.Provider[*Handler]` en un servidor singleton; con
`newman.Resolve` se suman ~8 ns de búsqueda.
³ [`bench/scope`](bench/scope): `newmanBeginScope`, un handler cuyos dos
repositorios comparten la transacción del scope, y `End`, que la confirma. La
diferencia es la asignación del scope y el lock de su slot lazy.

## Como librería: `gen`

[`github.com/keltam-labs/newman/gen`](gen/gen.go) corre newman desde otro
programa, como hace netman para encadenar tagman, newman y su propio
generador en memoria:

```go
res, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}, Overlay: previos})
if err != nil { ... }      // no se pudo correr: falta go, se canceló ctx
if !res.OK() { ... }       // problemas en el código: res.Diagnostics
siguiente := res.Overlay() // los archivos nuevos, sin escribirlos
err = res.Write()          // o res.Check(), como -check
```

`Config.Overlay` son archivos que todavía no existen en disco (los de un
generador anterior), `NoVerify` deja la compilación de prueba para quien
orquesta, y `res.Program` es lo mismo que imprime `-inspect`: con él, otro
generador sabe cómo llamar a cada módulo desde el paquete de salida. Los
`Diagnostic` tienen la misma forma JSON que los de tagman.

### Varios grafos en un módulo

Selecciona el paquete que recibe el grafo con `TargetPackage` y los módulos
que necesita el binario con `Roots`:

```go
res, err := gen.Run(ctx, gen.Config{
	Dir: dir,
	Patterns: []string{"./..."},
	TargetPackage: "example.com/app/cmd/mcp",
	Roots: []gen.ModuleKey{
		gen.NamedTypeKey("example.com/app/internal/orders/api", "*OrdersMCP", ""),
		gen.NamedTypeKey("example.com/app/internal/settings", "*Settings", ""),
	},
})
```

El destino debe estar entre los paquetes escaneados. Solo se buscan
`NewmanApplication` y `NewmanScope` allí. Con `Output` vacío, el grafo se
genera en `newman_gen.go` dentro del destino, aunque este no declare
ninguna de las dos funciones. Si se indica `Output`, debe estar en ese
directorio. Se conservan los grafos de los otros paquetes en disco y
durante la verificación. Los constructores de otros paquetes `main` quedan
fuera de los candidatos del grafo.

Cada clave combina el tipo de Go cualificado con su import path (como se
muestra en `Program.Modules`) y el identificador de `//newman:named`, vacío
para el módulo por defecto. Con `Roots: nil` entran todos los candidatos.
Una lista no nula selecciona el cierre transitivo de sus módulos, las
dependencias de `NewmanApplication` y los valores de `NewmanScope`. Con una
lista vacía solo se conservan los módulos de la entrada. El cierre incluye
bindings, providers y colecciones. Las comprobaciones del grafo se aplican
al cierre, que también es lo que describe `Result.Program`. Un módulo
faltante en el cierre se reporta con la cadena de dependencias.

Los archivos `newman_structs_gen.go` se emiten con todos los structs
seleccionados por las reglas de cada paquete escaneado, incluidos los que
quedaron fuera del grafo. Dos corridas con las mismas fuentes, tags y reglas
efectivas comparten los mismos archivos de constructores. La verificación
carga el destino y cada paquete donde se escribe o se retira un archivo de
constructores. Si un `main` hermano aún espera su grafo, se toleran sus
referencias pendientes a identificadores del grafo y se reportan los
errores de sus constructores.

Para el generador que corre **antes** que newman, sin sus archivos:

- `gen.DefaultFilename` (`newman_gen.go`), `gen.StructsFilename`
  (`newman_structs_gen.go`) y `gen.Header` (la primera línea de todo archivo
  generado) dicen qué archivos son de newman, y `gen.IsGenerated(src)`, si un
  archivo con uno de esos nombres lo generó newman: empieza con esa línea.
  Durante el análisis, newman vacía esos archivos en el overlay para
  excluir declaraciones desactualizadas. Sin `TargetPackage`, lo hace en
  los paquetes escaneados y en los que estos importan dentro del módulo
  principal, incluyendo los archivos con el nombre indicado en `Output`
  (`-out`). Con `TargetPackage`, vacía los archivos de grafo solo en el
  destino (`newman_gen.go` y el nombre de `Output` si se indicó), y los
  archivos de constructores solo en los paquetes escaneados.
- `gen.Declares(cfg)` devuelve una función que dice si un identificador lo
  declaran los archivos que newman genera para `cfg`: los de `newman_gen.go`
  (`runApp`, `newmanContainer`, `newmanBeginScope`...) y los constructores
  `New<T>` o `new<T>` de las reglas `structs` del `newman.yaml` que `Run` lee
  con ese `cfg`. Es lo que newman tolera como `undefined` mientras analiza, y
  sirve para que el generador anterior tolere lo mismo:

  ```go
  tagman.Config{Dir: dir, Patterns: patrones, Pending: gen.Declares(cfg)}
  ```

  Recibe el nombre como lo escribe el compilador, con o sin el paquete
  (`users.NewUsersController`). Lee `newman.yaml` una vez, al llamarla, y no
  carga paquetes: responde solo por el nombre, así que acepta lo que newman
  **puede** declarar (`newmanBeginScope` aunque no haya scopes;
  `NewUsersController` en cualquier paquete si una regla tiene
  `structs: "*Controller"`, sin mirar su `packages`) y nada que solo se le
  parezca (`newmanOtro`, el `New<T>` de un tipo sin regla). Sin `newman.yaml`,
  o con uno que no se puede leer o tiene errores, quedan solo los de
  `newman_gen.go`; el problema lo reporta `Run`.

Para validar una edición de `newman.yaml` en memoria, usa
`gen.ParseConfig(path, data)`. Devuelve un `*gen.ConfigFile` con las reglas en
el orden del archivo y sus posiciones, o `nil` con los mismos diagnósticos de
configuración que `Run` (NM601). Usa `path` en las posiciones, analiza los bytes
recibidos y no lee ni escribe archivos ni carga paquetes.
`rule.MatchesStruct(name, pkgPath)` comprueba los patrones de nombre e importación
igual que newman al generar. `gen.FindConfig(dir)` devuelve la ruta absoluta del
archivo que aplicaría `Run`, o una ruta vacía si no encuentra uno hasta la raíz
del módulo (el primer directorio con `go.mod`; sin ninguno, hasta la raíz del
sistema de archivos).

## Cambios incompatibles

- **Sin publicar**. Actualiza los imports y las directivas `go:generate` de
  newman a `github.com/keltam-labs/newman` y vuelve a generar el código.

- **v0.10.0:** `gen.Config` incorpora `TargetPackage` y `Roots`. Los
  literales de Go sin nombres de campo deben migrar a literales con nombres.

- **v0.8.0:** Las apps con colisiones de nombres base en capas de
  `internal/<feature>/` deben regenerar y actualizar sus llamadas a
  `newmanReplace(t)` con los [nombres cualificados por feature](#reemplazar-módulos-en-pruebas).
  Para esos módulos también cambian los campos `method` y `replacer` de
  `Result.Program` del paquete `gen` y de la salida de `-inspect`.
  Los nombres de módulos sin colisión se conservan.

- **v0.6.0:**
  - El paquete `internal/generator` pasa a ser el paquete público `gen`, con
    `Run(ctx, Config)` y `Result.Diagnostics` en lugar de un error con los
    diagnósticos.
  - Los archivos generados ya no llevan `//go:build !newmangen`: newman deja
    fuera los suyos con un overlay. Un archivo generado por v0.6 no se puede
    regenerar con v0.5 (lo trata como código tuyo, NM108): borra el
    `newman_gen.go` si vuelves atrás.
  - Sin `NewmanApplication`, el archivo va junto a `NewmanScope` sin necesitar
    `-out`, y declara `newmanStart` y `newmanClose`, que pasan a estar
    reservados. `//newman:eager` ya no avisa NM206 en ese caso.

## Licencia

[MIT](LICENSE). El gopher del logo está basado en el Go Gopher de Renée French,
con licencia [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
