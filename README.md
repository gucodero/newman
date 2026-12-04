![Newman: dependency injection for Go](doc/logo.jpeg)

Inyector de dependencias para Go basado en **convención de nombres** y
**generación de código**.

- Detecta constructores por su sufijo: `New<Nombre>Factory` y `New<Nombre>Singleton`.
- Construye un **grafo acíclico dirigido (DAG)** con todas las dependencias y
  reporta ciclos, dependencias faltantes y duplicados **antes de compilar**,
  con posiciones `archivo:línea:columna`.
- Genera el cableado en `newman_gen.go`: los singletons son **lazy** y el
  entry point `runApp(NewmanApplication)` resuelve todo **sin reflection**.
- Además, cualquier módulo se puede resolver por tipo con `newman.Resolve[T]`.

```go
func NewDBSingleton(cfg *Config) (*sql.DB, error)          // una sola instancia, creada al primer uso
func NewUserServiceFactory(db *sql.DB) *UserService        // instancia nueva en cada resolución

func NewmanApplication(svc *UserService) error { ... }     // tu aplicación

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
- [Factory vs Singleton](#factory-vs-singleton)
- [Entry point: NewmanApplication y runApp](#entry-point-newmanapplication-y-runapp)
- [Resolver por tipo: newman.Resolve](#resolver-por-tipo-newmanresolve)
- [Errores detectados en generación](#errores-detectados-en-generación)
- [Errores en tiempo de ejecución](#errores-en-tiempo-de-ejecución)
- [CLI](#cli)
- [El código generado](#el-código-generado)
- [Uso manual del container](#uso-manual-del-container)
- [Reglas y limitaciones](#reglas-y-limitaciones)
- [Arquitectura](#arquitectura)
- [Ejemplos y pruebas](#ejemplos-y-pruebas)
- [Benchmarks](#benchmarks)

## Instalación

```sh
go get github.com/gucodero/newman
```

Requiere Go 1.23 o superior. El paquete de runtime (`github.com/gucodero/newman`)
sólo depende de la librería estándar; las dependencias del generador
(`golang.org/x/tools`, `github.com/dominikbraun/graph`) no llegan a tu binario.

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

//go:generate go run github.com/gucodero/newman/cmd/newman ./...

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
| Clave del módulo | El tipo de retorno `T`, exacto (`*Repo`, `Repo` y la interfaz `Store` son claves distintas) |
| Dependencias | Los parámetros del constructor; cada tipo debe tener **exactamente un** proveedor |
| Entry point | `func NewmanApplication(deps...)` o `func NewmanApplication(deps...) error` |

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

## Factory vs Singleton

| | Factory | Singleton |
|---|---|---|
| Instancias | Una nueva en cada resolución | Una para todo el proceso |
| Cuándo se construye | Cada vez que se resuelve | En la primera resolución (**lazy**) |
| Concurrencia | — | Thread-safe: construcciones concurrentes esperan a la primera; ya construido, leerlo no toma ningún lock |
| Si el constructor falla | Se devuelve el error | Se devuelve el error y **no se cachea**: el siguiente intento reintenta. Las llamadas que estaban esperando esa construcción reciben el mismo error en vez de reintentar una tras otra |

Nada se construye al arrancar: crear el container sólo registra los módulos.
Un singleton que depende de una factory recibe **una** instancia de esa factory
para toda su vida; newman lo avisa con un *warning* (dependencia cautiva):

```
main.go:9:6: newman: warning: singleton main.NewCacheSingleton depends on factory main.NewRequestFactory; it will keep a single *main.Request for its whole life
```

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

## Resolver por tipo: newman.Resolve

`newmanContainer()` (generado) devuelve un `*newman.Container` con todos los
módulos registrados de forma lazy. El container mismo también se crea en la
primera llamada (`sync.OnceValue`).

```go
c := newmanContainer()

db, err := newman.Resolve[database.DB](c)     // interfaces: usa el tipo de la interfaz
svc := newman.MustResolve[*service.Report](c) // panic si falla

newman.Has[*service.Report](c)                 // true, no construye nada
newman.ScopeOf[*service.Report](c)             // newman.ScopeFactory, true
```

`Resolve` usa reflection **sólo** para buscar el tipo en el mapa
(`reflect.TypeFor[T]()`); el proveedor se invoca como función tipada
`func() (T, error)`. Los módulos resueltos por `Resolve` y por `runApp` son los
mismos: un singleton es la misma instancia por ambos caminos. Después de crear
el container, las búsquedas no toman ningún lock, así que escalan con los
núcleos.

Si el tipo no está registrado, el error envuelve `newman.ErrNotRegistered`:

```go
if errors.Is(err, newman.ErrNotRegistered) { ... }
```

## Errores detectados en generación

Todos los errores se acumulan (no sólo el primero), se ordenan por posición y
se imprimen con el formato del compilador de Go; `go generate` termina con
código 1.

**Dependencia circular** (con la ruta completa del ciclo):

```
c/c.go:9:6: newman: circular dependency detected
	   *c.C (c.NewCSingleton, singleton)
	-> c.Pinger (main.NewPingerFactory, factory)
	-> *a.A (a.NewASingleton, singleton)
	-> *b.B (b.NewBFactory, factory)
	-> *c.C (c.NewCSingleton, singleton)
```

**Proveedor faltante**, con sugerencias (implementaciones de la interfaz,
confusión entre `T` y `*T`):

```
main.go:17:24: newman: no provider for main.Store, required by parameter s of main.NewServiceFactory
	hint: main.NewSQLStoreSingleton provides *main.SQLStore, which implements main.Store; make it return main.Store to bind it
	declare a constructor New<Name>Factory or New<Name>Singleton that returns main.Store
main.go:17:33: newman: no provider for *main.Config, required by parameter c of main.NewServiceFactory
	hint: main.NewConfigSingleton provides main.Config; did you mean that type?
	declare a constructor New<Name>Factory or New<Name>Singleton that returns *main.Config
```

**Proveedores duplicados**:

```
main.go:5:6: newman: multiple providers for *main.DB; a type must have exactly one constructor
	main.NewDBSingleton at main.go:5:6
	main.NewDatabaseFactory at main.go:7:6
```

**Firmas inválidas**:

```
main.go:5:6: newman: constructor main.NewVariadicFactory must not be variadic
main.go:7:6: newman: constructor main.NewGenericSingleton must not be generic
main.go:11:6: newman: constructor main.NewTwoValuesSingleton must return T or (T, error); it returns (*main.T, *main.T)
main.go:20:6: newman: NewmanApplication must return nothing or error; it returns int
```

Otros: constructores o tipos no exportados de otros paquetes, constructores en
otro paquete `main`, más de un `NewmanApplication`, identificadores reservados
(`runApp`, `newmanContainer`, `newmanModules`, `newmanInstance`) declarados por
el usuario, y cualquier error de compilación propio del código analizado.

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

## CLI

```
newman [flags] [packages]

  -out file   archivo de salida (por defecto: newman_gen.go junto a NewmanApplication)
  -tags list  build tags adicionales, separados por comas
  -dot file   escribe además el grafo en formato Graphviz DOT
  -dry-run    imprime el código generado en stdout en lugar de escribirlo
```

- `packages` son patrones de `go list` (`./...`, `./cmd/api`, ...); por defecto `.`.
- Sin `NewmanApplication` debes indicar `-out` dentro de uno de los paquetes
  analizados; entonces sólo se genera el container (sin `runApp`).
- Visualizar el grafo: `newman -dot graph.dot ./... && dot -Tsvg graph.dot > graph.svg`
  (singletons en caja gruesa, factories en caja punteada).

## El código generado

Extracto de [examples/basic/newman_gen.go](examples/basic/newman_gen.go):

```go
// Code generated by newman. DO NOT EDIT.

//go:build !newmangen

package main

type newmanModules struct {
	container                   *newman.Container
	configSingletonLazy         newman.Lazy[*Config]
	loggerSingletonLazy         newman.Lazy[Logger]
	userRepositorySingletonLazy newman.Lazy[*UserRepository]
}

var newmanInstance = sync.OnceValue(func() *newmanModules {
	m := &newmanModules{container: newman.NewContainer()}
	newman.Bind[*Config](m.container, newman.ScopeSingleton, m.configSingleton)
	newman.Bind[*UserService](m.container, newman.ScopeFactory, m.userServiceFactory)
	// ...
	return m
})

func runApp(app func(*UserService, Logger) error) error {
	m := newmanInstance()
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
- La salida es determinista (orden topológico estable) y pasa por `gofmt`.
- Los imports se renombran si chocan entre sí, con identificadores de tu
  paquete o con variables del código generado (p. ej. `http2 "net/http"`
  cuando también importas un paquete propio llamado `http`).
- Si dos constructores tienen el mismo nombre en paquetes distintos
  (`user.NewRepositorySingleton`, `order.NewRepositorySingleton`), los métodos
  se prefijan con el paquete: `userRepositorySingleton`, `orderRepositorySingleton`.
- La restricción `//go:build !newmangen` excluye el archivo generado del
  análisis: un `newman_gen.go` desactualizado nunca impide regenerar.

## Uso manual del container

El runtime puede usarse sin el generador:

```go
c := newman.NewContainer()

newman.RegisterSingleton[Database](c, newman.Infallible(NewPostgresDB)) // func() Database
newman.RegisterFactory(c, func() (*Session, error) { return NewSession() })

db, err := newman.Resolve[Database](c)
```

| Función | Descripción |
|---|---|
| `NewContainer()` | Container vacío, seguro para uso concurrente |
| `RegisterFactory[T](c, func() (T, error))` | Registra una factory |
| `RegisterSingleton[T](c, func() (T, error))` | Registra un singleton lazy |
| `Bind[T](c, scope, func() (T, error))` | Registra tal cual, sin cache (lo usa el código generado) |
| `Infallible(func() T)` | Adapta un constructor sin error |
| `Resolve[T](c)` / `MustResolve[T](c)` | Resuelve por tipo |
| `Has[T](c)` / `ScopeOf[T](c)` / `c.Types()` | Introspección sin construir nada |
| `Lazy[T]` | Holder lazy thread-safe que no cachea errores |

Registrar dos veces el mismo tipo provoca `panic` (un tipo, un proveedor).

## Reglas y limitaciones

- **Un proveedor por tipo exacto.** No hay *auto-binding* de interfaces: si un
  consumidor pide `Store`, algún constructor debe devolver `Store`. Los hints
  de error te dicen qué implementación existe.
- Para dos valores del mismo tipo subyacente (p. ej. dos `string`), declara
  tipos distintos: `type DSN string`, `type APIKey string`.
- Sin constructores genéricos ni variádicos.
- No hay funciones de limpieza (`Close`) gestionadas por newman: ciérralas tú
  en `NewmanApplication`.
- `runApp` y `newmanContainer` son no exportados y viven en el paquete de
  `NewmanApplication` (normalmente `main`). Para usar el container en otros
  paquetes, pásalo como argumento.
- Si una construcción entra en pánico, el pánico se propaga; un singleton que
  entra en pánico se reintenta en la siguiente resolución.
- Reservado: el build tag `newmangen` y los identificadores `runApp`,
  `newmanContainer`, `newmanModules` y `newmanInstance` en el paquete de salida.

## Arquitectura

```
newman/                 runtime (sólo stdlib): Container, Lazy[T], Bind, Resolve[T], BuildError
cmd/newman/             CLI usada desde //go:generate
internal/analysis/      paso 1: go/packages + go/types → constructores y NewmanApplication
internal/depgraph/      paso 2: DAG con github.com/dominikbraun/graph (PreventCycles,
                        ShortestPath para reconstruir ciclos, StableTopologicalSort, DOT)
internal/codegen/       paso 3: genera newman_gen.go (módulos, container, runApp) + gofmt
internal/generator/     orquesta los tres pasos y elige el paquete de salida
internal/diag/          diagnósticos estilo compilador
examples/               ejemplos ejecutables
```

Detalle del diseño en [PLAN.md](PLAN.md).

## Ejemplos y pruebas

- [examples/basic](examples/basic): un paquete, interfaz, singletons, factory, `Resolve`.
- [examples/multipkg](examples/multipkg): varios paquetes, constructores con
  error, choque de nombres de paquetes (`transport/http` vs `net/http`),
  constructores con el mismo nombre, laziness observable.
- [internal/generator/testdata](internal/generator/testdata): un fixture por
  caso de error (ciclo, auto-ciclo, faltante, duplicado, firmas inválidas,
  no exportados, dos aplicaciones, identificadores reservados, archivo generado
  obsoleto, colisiones de imports, dependencia cautiva).

```sh
go generate ./examples/...     # regenera los ejemplos
go run ./examples/multipkg
APP_DSN=invalid go run ./examples/multipkg   # newman: config.NewConfigSingleton: APP_DSN is invalid

go test ./...                  # incluye un test que falla si los newman_gen.go están desactualizados
go test ./internal/generator -update   # reescribe los newman_gen.go de los ejemplos
```

Las pruebas del generador cargan cada fixture con `go/packages`, generan el
código y lo vuelven a type-checkear mediante *overlays*, de modo que se
verifica que el código generado compila sin escribir nada en disco.

## Benchmarks

```sh
go run ./bench          # mide, compara con la ejecución anterior y guarda el historial
open bench/index.html   # gráficos del cambio y del historial de cada benchmark
```

Mide el runtime (`Lazy`, `Resolve`, registro) y un grafo con forma de servicio
real cableado con código generado, frente al mismo grafo cableado a mano. Cada
ejecución se compara con la anterior (mediana y prueba U de Mann-Whitney) y se
guarda en `bench/results/`. Detalles y opciones en [bench/README.md](bench/README.md).

## Licencia

[MIT](LICENSE). El gopher del logo está basado en el Go Gopher de Renée French,
con licencia [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
