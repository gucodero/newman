package diag

import (
	"fmt"
	"strings"
)

// Code identifies a kind of problem. Codes are stable: a code keeps its
// meaning across versions and a retired one is never reused.
type Code string

// The codes, by stage: NM0xx loading and output, NM1xx declarations, NM2xx
// directives, NM3xx access from the output package, NM4xx the dependency
// graph, NM5xx scopes and lifetimes, NM6xx newman.yaml, NM9xx bugs in
// newman.
const (
	CompileError     Code = "NM001"
	NoPackages       Code = "NM002"
	NoApplication    Code = "NM003"
	OutputDirectory  Code = "NM004"
	OutputPackage    Code = "NM005"
	TargetNotScanned Code = "NM006"
	TargetOutput     Code = "NM007"
	BadResult        Code = "NM101"
	ReturnsProvider  Code = "NM102"
	ReturnsAll       Code = "NM103"
	GenericFunc      Code = "NM104"
	BadApplication   Code = "NM105"
	BadScopeDecl     Code = "NM106"
	DeclaredTwice    Code = "NM107"
	Reserved         Code = "NM108"
	HiddenType       Code = "NM109"
	BadStruct        Code = "NM110"
	ConstructorTaken Code = "NM111"
	BadField         Code = "NM112"
	BadInit          Code = "NM113"
	UnknownDirective Code = "NM201"
	Malformed        Code = "NM202"
	Misplaced        Code = "NM203"
	BadInject        Code = "NM204"
	BadEager         Code = "NM205"
	EagerWithoutApp  Code = "NM206"
	BadArg           Code = "NM207"
	BadBind          Code = "NM208"
	ScopeElsewhere   Code = "NM301"
	UnexportedType   Code = "NM302"
	InternalType     Code = "NM303"
	MainConstructor  Code = "NM304"
	InternalFunc     Code = "NM305"
	UnexportedFunc   Code = "NM306"
	NoProvider       Code = "NM401"
	NoDefault        Code = "NM402"
	NoNamed          Code = "NM403"
	Duplicate        Code = "NM404"
	Cycle            Code = "NM405"
	CollectedArgs    Code = "NM406"
	ArgsMismatch     Code = "NM407"
	EmptyCollection  Code = "NM408"
	RootNotFound     Code = "NM409"
	AmbiguousRoot    Code = "NM410"
	OutlivesScope    Code = "NM501"
	Captive          Code = "NM502"
	BadConfig        Code = "NM601"
	RuleConflict     Code = "NM602"
	UnusedRule       Code = "NM603"
	Internal         Code = "NM901"
)

// Info documents a code.
type Info struct {
	Code     Code
	Severity Severity
	// Title says in a few words what is wrong.
	Title string
	// Text explains why it is a problem and how to fix it, in Markdown.
	Text string
}

// DocURL is where the documentation of every code lives, one anchor per code.
const DocURL = "https://github.com/keltam-labs/newman/blob/main/doc/diagnostics.md"

// URL returns the address of the documentation of the code.
func (i Info) URL() string { return DocURL + "#" + strings.ToLower(string(i.Code)) }

// Explain returns the documentation of code.
func Explain(code Code) (Info, bool) {
	for _, i := range infos {
		if i.Code == code {
			return i, true
		}
	}
	return Info{}, false
}

// Codes returns the documentation of every code, in order.
func Codes() []Info { return append([]Info(nil), infos...) }

func (s Severity) String() string {
	if s == Warning {
		return "warning"
	}
	return "error"
}

// Markdown renders the documentation of every code, the content of
// doc/diagnostics.md.
func Markdown() string {
	var b strings.Builder
	b.WriteString(`# Diagnósticos de newman

Cada problema que newman reporta lleva un código estable al final de la
primera línea:

` + "```" + `
main.go:9:20: newman: no provider for *main.DB, required by parameter db of main.NewRepoFactory (NM401)
` + "```" + `

Un código no cambia de significado entre versiones. ` + "`newman -explain NM401`" + `
muestra su explicación sin salir de la terminal, y ` + "`newman -json`" + ` entrega
los diagnósticos con su código y el enlace a esta página.

Este archivo se genera desde ` + "`internal/diag/codes.go`" + `
(` + "`go test ./internal/diag -update`" + `).

| Código | Gravedad | Problema |
|---|---|---|
`)
	for _, i := range infos {
		fmt.Fprintf(&b, "| [%s](#%s) | %s | %s |\n", i.Code, strings.ToLower(string(i.Code)), i.Severity, i.Title)
	}
	for _, i := range infos {
		fmt.Fprintf(&b, "\n<a id=\"%s\"></a>\n\n## %s: %s\n\n%s\n", strings.ToLower(string(i.Code)), i.Code, i.Title, strings.TrimSpace(i.Text))
	}
	return b.String()
}

// The texts are in Spanish, like the rest of the documentation of newman.
var infos = []Info{
	{CompileError, Error, "El código analizado no compila", `
newman analiza los paquetes con el type checker de Go y no puede seguir si
alguno tiene errores de compilación, un import que no existe o un patrón que
no coincide con ningún directorio. El mensaje es el del compilador.

Corrígelo como harías con ` + "`go build`" + `. El archivo generado por newman no
participa: newman lo deja fuera mientras analiza, así que un ` + "`newman_gen.go`" + `
desactualizado no causa este error.`},

	{NoPackages, Error, "Ningún paquete coincide con los patrones", `
Los patrones (por ejemplo ` + "`./...`" + `) no encontraron paquetes de Go.

Ejecuta newman desde el directorio del módulo, o revisa los patrones y los
build tags que pasas con ` + "`-tags`" + `.`},

	{NoApplication, Error, "No hay NewmanApplication ni NewmanScope", `
newman escribe el archivo generado junto a ` + "`NewmanApplication`" + `, el entry point
de la aplicación, o si no hay, junto a ` + "`NewmanScope`" + `, y no encontró ninguno.

Declara ` + "`func NewmanApplication(...)`" + ` en el paquete main, o pasa ` + "`-out`" + ` para
elegir el paquete que recibe el archivo, por ejemplo en una librería sin entry
point.`},

	{OutputDirectory, Error, "El directorio de -out no tiene ningún paquete escaneado", `
El archivo de ` + "`-out`" + ` tiene que ir en el directorio de uno de los paquetes que
newman analiza, porque pasa a formar parte de ese paquete.

Revisa la ruta, o incluye ese paquete en los patrones.`},

	{OutputPackage, Error, "-out está en otro paquete que NewmanApplication", `
El archivo generado declara ` + "`runApp`" + `, que llama a ` + "`NewmanApplication`" + ` y que el
programa usa desde ese mismo paquete. Con ` + "`-out`" + ` en otro paquete, ` + "`runApp`" + `
quedaría fuera de su alcance y el programa no compilaría.

Quita ` + "`-out`" + ` para generar junto a ` + "`NewmanApplication`" + `, o pon la ruta en el
directorio de su paquete.`},

	{TargetNotScanned, Error, "El paquete de destino no se escaneó", `
El import path de ` + "`gen.Config.TargetPackage`" + ` tiene que corresponder a
un paquete escaneado. Incluye el paquete en los patrones de generación y
comprueba que sus archivos estén habilitados con los tags actuales.`},

	{TargetOutput, Error, "La salida no corresponde al paquete de destino", `
Con ` + "`TargetPackage`" + `, el archivo indicado en ` + "`Output`" + ` debe estar
en el directorio del destino y tener un nombre distinto del archivo de
constructores compartido. Deja ` + "`Output`" + ` vacío para usar
` + "`newman_gen.go`" + ` en el destino.`},

	{BadResult, Error, "El constructor no devuelve T ni (T, error)", `
Un constructor (` + "`New<Name>Factory`" + `, ` + "`New<Name>Singleton`" + ` o
` + "`New<Name>Scoped`" + `) provee un solo módulo: devuelve un valor, o un valor y un
` + "`error`" + `.

Si necesitas varios valores, declara un constructor por cada uno o agrúpalos
en un struct.`},

	{ReturnsProvider, Error, "El constructor devuelve un newman.Provider", `
newman crea los providers: un constructor devuelve el valor, y quien quiera
resolverlo más tarde pide ` + "`newman.Provider[T]`" + ` (o ` + "`Provider1`" + `…` + "`Provider3`" + `)
como parámetro.

Devuelve ` + "`T`" + ` desde el constructor.`},

	{ReturnsAll, Error, "El constructor devuelve un newman.All", `
newman reúne los módulos de un tipo en ` + "`newman.All[T]`" + `; un constructor no
puede devolver uno.

Declara un constructor por elemento (con ` + "`//newman:named`" + ` para distinguirlos)
y pide ` + "`newman.All[T]`" + ` donde los necesites.`},

	{GenericFunc, Error, "Función genérica o variádica", `
newman tiene que saber al generar qué recibe y qué devuelve cada función. Un
constructor, ` + "`NewmanApplication`" + ` o ` + "`NewmanScope`" + ` no puede tener parámetros de
tipo ni un parámetro ` + "`...T`" + `.

Declara un constructor por instancia del tipo genérico
(` + "`func NewIntCacheSingleton() *Cache[int]`" + `), y en lugar de ` + "`...T`" + ` recibe
un slice o un ` + "`newman.All[T]`" + `.`},

	{BadApplication, Error, "NewmanApplication devuelve algo distinto de nada o error", `
` + "`runApp`" + ` llama a ` + "`NewmanApplication`" + ` y devuelve su error, si lo tiene.

Haz que devuelva ` + "`error`" + ` o nada.`},

	{BadScopeDecl, Error, "NewmanScope mal declarado", `
` + "`NewmanScope`" + ` solo declara los valores que recibe cada scope: no devuelve
nada, sus parámetros no pueden ser ` + "`newman.Provider`" + ` ni ` + "`newman.All`" + `, y cada
uno necesita su propio tipo, porque es el tipo lo que identifica el valor.

Para dos valores del mismo tipo base, declara un tipo para cada uno:
` + "`type RequestID string`" + `.`},

	{DeclaredTwice, Error, "NewmanApplication o NewmanScope declarado en varios paquetes", `
Un programa tiene un solo entry point y un solo scope.

Si los patrones escanean varios programas, limítalos al que quieres generar
(` + "`./cmd/api/...`" + `), o quita la declaración sobrante.`},

	{Reserved, Error, "Identificador reservado por el código generado", `
El archivo generado declara ` + "`runApp`" + `, ` + "`newmanContainer`" + `, ` + "`newmanClose`" + `,
` + "`newmanReplace`" + `, ` + "`newmanReplacer`" + `, ` + "`newmanReplacements`" + `,
` + "`newmanModules`" + `, ` + "`newmanInstance`" + `, ` + "`newmanBeginScope`" + ` y ` + "`newmanScope`" + `
en el paquete de salida.

Renombra tu declaración.`},

	{HiddenType, Error, "Un tipo tiene el nombre de una variable del código generado", `
Las funciones generadas declaran variables como ` + "`m`" + `, ` + "`s`" + `, ` + "`out`" + `, ` + "`err`" + `,
` + "`r`" + `, ` + "`v`" + `, ` + "`p0`" + ` o ` + "`a0`" + `. Un tipo del paquete de salida con uno de esos
nombres queda oculto por la variable justo donde el código generado tendría
que escribirlo, y el archivo no compilaría.

Renombra el tipo.`},

	{BadStruct, Error, "Una regla structs coincide con un tipo que no puede ser módulo", `
Una regla ` + "`structs`" + ` de ` + "`newman.yaml`" + ` coincide con un tipo que no es un struct
(una interfaz, un tipo básico), con un alias o con un struct genérico. El
módulo de un struct ` + "`T`" + ` es ` + "`*T`" + `, construido con sus campos.

Ajusta el patrón de la regla, o limítala con ` + "`packages`" + `, para que solo
coincida con structs no genéricos.`},

	{ConstructorTaken, Error, "El constructor de un struct ya está declarado", `
newman genera el constructor ` + "`New<Tipo>`" + ` de cada módulo desde struct en
` + "`newman_structs_gen.go`" + `, en el paquete del tipo. Si el paquete ya declara una
función con ese nombre, las dos chocarían.

Borra la función, si es un constructor escrito a mano que newman ya
reemplaza, o ajusta la regla para que no coincida con el tipo y deja el
constructor como está.`},

	{BadField, Error, "Tag newman inválido en un campo", `
Todos los campos de un módulo desde struct se inyectan. El tag ` + "`newman`" + ` solo
acepta dos formas:

` + "```go" + `
type UsersController struct {
	users   *UsersService
	db      *sql.DB  ` + "`newman:\"replica\"`" + ` // recibe el módulo con ese identificador
	metrics *Metrics ` + "`newman:\"-\"`" + `       // no se inyecta
}
` + "```" + `

Un campo ` + "`newman.All[T]`" + ` recibe todos los módulos del tipo y no lleva
identificador.`},

	{BadInit, Error, "Init con una firma inválida", `
Si ` + "`*T`" + ` tiene un método ` + "`Init`" + `, el constructor generado lo llama una vez
asignados los campos, para terminar de preparar el valor. Debe ser ` + "`Init()`" + ` o
` + "`Init() error`" + `; con error, el constructor devuelve ` + "`(*T, error)`" + `.

Si el método no es eso, renómbralo.`},

	{UnknownDirective, Error, "Directiva desconocida", `
Las directivas de newman son ` + "`//newman:named`" + `, ` + "`//newman:inject`" + `,
` + "`//newman:eager`" + `, ` + "`//newman:bind`" + ` y ` + "`//newman:arg`" + `. El mensaje sugiere la
más parecida.`},

	{Malformed, Error, "Directiva mal escrita", `
La directiva tiene un número de argumentos que no le corresponde, un
identificador inválido (uno válido es una letra seguida de letras, dígitos,
` + "`_`" + `, ` + "`-`" + ` o ` + "`.`" + `) o está repetida.

También cubre ` + "`// newman:...`" + ` con un espacio después de ` + "`//`" + `: Go no lo trata
como directiva. Escríbela ` + "`//newman:...`" + `.`},

	{Misplaced, Error, "Directiva en un lugar que no le corresponde", `
Las directivas van en el comentario de documentación de un constructor, justo
encima de la función y sin una línea en blanco en medio. No se permiten en
métodos, en ` + "`NewmanScope`" + ` ni en funciones que no son constructores, y
` + "`NewmanApplication`" + ` solo acepta ` + "`//newman:inject`" + `.`},

	{BadInject, Error, "//newman:inject no corresponde a un parámetro", `
` + "`//newman:inject <parámetro>=<nombre>`" + ` elige qué instancia con identificador
recibe un parámetro. El parámetro tiene que existir y tener nombre (un ` + "`_`" + ` no
se puede elegir), y no puede ser un ` + "`newman.All[T]`" + `, que ya recibe todas las
instancias del tipo.`},

	{BadEager, Error, "//newman:eager fuera de un singleton", `
` + "`//newman:eager`" + ` construye un singleton al arrancar. Una factory o un módulo
scoped no tienen un único valor que construir.

Quita la directiva, o convierte el constructor en ` + "`New<Name>Singleton`" + `.`},

	{EagerWithoutApp, Warning, "//newman:eager sin NewmanApplication (ya no se informa)", `
Hasta v0.5, sin ` + "`NewmanApplication`" + ` nadie construía los singletons eager al
arrancar. Desde v0.6.0 el archivo generado declara ` + "`newmanStart`" + `, que los
construye, para que lo llame el entry point del programa: newman ya no informa
este código, que queda reservado.`},

	{BadArg, Error, "//newman:arg mal usado", `
` + "`//newman:arg`" + ` marca los parámetros que una factory recibe en cada llamada en
lugar de resolverlos. Solo vale en factories, admite hasta tres parámetros,
cada uno tiene que existir y aparecer una vez, y no se combina con
` + "`//newman:inject`" + ` sobre el mismo parámetro ni con ` + "`//newman:bind`" + `.

Si necesitas más de tres argumentos, agrúpalos en un struct.`},

	{BadBind, Error, "//newman:bind mal usado", `
` + "`//newman:bind I`" + ` hace que el constructor provea además la interfaz ` + "`I`" + `. ` + "`I`" + `
tiene que ser un tipo de interfaz (no una restricción de tipos como
` + "`comparable`" + `), implementado por lo que devuelve el constructor y distinto de
ese tipo, y no se puede repetir. Se escribe como en Go, sin espacios; un tipo
genérico, con sus argumentos de tipo.`},

	{ScopeElsewhere, Error, "NewmanScope fuera del paquete de salida", `
` + "`newmanBeginScope`" + ` recibe los parámetros de ` + "`NewmanScope`" + ` y se genera en el
paquete de salida (el de ` + "`NewmanApplication`" + `, o el de ` + "`-out`" + `).

Mueve ` + "`NewmanScope`" + ` a ese paquete.`},

	{UnexportedType, Error, "Tipo no exportado de otro paquete", `
El código generado vive en el paquete de salida y tiene que escribir los tipos
de los módulos, de las colecciones, de los argumentos y de los parámetros de
` + "`NewmanApplication`" + `. Un tipo no exportado de otro paquete, o un campo o método
no exportado dentro de un tipo sin nombre, no se puede escribir desde ahí.

Exporta el tipo, o mueve el constructor al paquete de salida.`},

	{InternalType, Error, "Tipo de un paquete internal que el paquete de salida no puede importar", `
Go solo permite importar ` + "`a/b/internal/...`" + ` desde ` + "`a/b`" + ` y sus subpaquetes, y
el código generado tendría que escribir ese tipo.

Mueve el paquete de salida, o expón el tipo con un alias en un paquete que sí
pueda importar (` + "`type Pool = pg.Pool`" + `).`},

	{MainConstructor, Error, "Constructor en otro paquete main", `
Un paquete ` + "`main`" + ` no se puede importar, así que el código generado no puede
llamar a sus constructores.

Mueve el constructor a un paquete de librería, o limita los patrones al
programa que generas.`},

	{InternalFunc, Error, "Constructor en un paquete internal que el paquete de salida no puede importar", `
Go solo permite importar ` + "`a/b/internal/...`" + ` desde ` + "`a/b`" + ` y sus subpaquetes, y
el código generado tendría que llamar a ese constructor.

Mueve el constructor o el paquete de salida.`},

	{UnexportedFunc, Error, "Constructor no exportado de otro paquete", `
El código generado vive en el paquete de salida y no puede llamar a una
función no exportada de otro paquete.

Exporta el constructor, o muévelo al paquete de salida.`},

	{NoProvider, Error, "No hay proveedor para un tipo", `
Un parámetro necesita un tipo que ningún constructor devuelve. newman no hace
*auto-binding*: si se pide una interfaz, algún constructor tiene que
devolverla o declararla con ` + "`//newman:bind`" + `.

Las pistas del mensaje señalan los constructores de tipos parecidos (el mismo
tipo con o sin puntero, o uno que implementa la interfaz). Si no hay ninguno,
declara ` + "`New<Name>Factory`" + ` o ` + "`New<Name>Singleton`" + ` para ese tipo.`},

	{NoDefault, Error, "Solo hay proveedores con identificador", `
El tipo tiene constructores con ` + "`//newman:named`" + `, pero ninguno sin
identificador, que es el que recibe un parámetro sin ` + "`//newman:inject`" + `.

Elige uno con ` + "`//newman:inject <parámetro>=<nombre>`" + ` en el consumidor (el
parámetro necesita un nombre), o declara un constructor sin ` + "`//newman:named`" + `.`},

	{NoNamed, Error, "No hay proveedor con ese identificador", `
` + "`//newman:inject`" + ` pide un identificador que ningún constructor del tipo declara
con ` + "`//newman:named`" + `. El mensaje lista los identificadores que existen.

Corrige el identificador, quita la directiva para recibir el proveedor por
defecto, o declara un constructor con ese ` + "`//newman:named`" + `.`},

	{Duplicate, Error, "Varios proveedores para el mismo tipo", `
Un tipo tiene a lo sumo un constructor por defecto, y cada identificador de
` + "`//newman:named`" + ` lo usa un solo constructor del tipo. El mensaje lista todos.

Da un identificador a los demás con ` + "`//newman:named <nombre>`" + `, o usa tipos
distintos para valores distintos.`},

	{Cycle, Error, "Dependencia circular", `
Los módulos se construyen antes que quienes los usan, y en un ciclo ninguno
puede ser el primero. El mensaje muestra el ciclo completo.

Rompe el ciclo extrayendo lo que ambos necesitan a un tercer módulo. Pedir un
` + "`newman.Provider[T]`" + ` no lo rompe: un provider también cuenta como
dependencia, porque llamarlo desde el constructor que lo recibe construiría el
ciclo de todas formas.`},

	{CollectedArgs, Error, "Una colección no puede tener módulos con argumentos", `
` + "`newman.All[T]`" + ` construye todos los módulos del tipo, y una factory con
` + "`//newman:arg`" + ` no se puede construir sin sus argumentos.

Quita esa factory de la colección (dale otro tipo), o pide sus providers por
separado.`},

	{ArgsMismatch, Error, "El parámetro no coincide con los argumentos del módulo", `
Una factory con ` + "`//newman:arg`" + ` se pide como ` + "`newman.Provider1[A, T]`" + `…
` + "`Provider3`" + `, con sus argumentos en orden; una sin argumentos, como ` + "`T`" + ` o
` + "`newman.Provider[T]`" + `.

Ajusta el tipo del parámetro a lo que el mensaje indica.`},

	{EmptyCollection, Warning, "Colección vacía", `
Ningún módulo provee el tipo de un ` + "`newman.All[T]`" + `, así que siempre llegará
vacío. Suele ser un tipo equivocado (con o sin puntero) o un constructor que
falta.`},

	{RootNotFound, Error, "La raíz no corresponde a un módulo del destino", `
Una clave de ` + "`gen.Config.Roots`" + ` debe identificar un módulo candidato
por su tipo con import paths completos y su identificador Newman (vacío para
el módulo por defecto). Corrige la clave o incorpora al destino el
constructor que provee el módulo.`},

	{AmbiguousRoot, Error, "La clave de raíz coincide con varios tipos distintos", `
Tipos distintos pueden tener la misma representación textual, por ejemplo
structs sin nombre con campos no exportados de paquetes distintos. Usa un
tipo nombrado distinto o un identificador Newman para elegir el módulo.`},

	{OutlivesScope, Error, "Un módulo dura más que el scope del que depende", `
Un singleton o ` + "`NewmanApplication`" + ` vive todo el proceso, y un valor scoped
existe una vez por scope: no puede depender de él, ni directamente ni a través
de una factory o de un ` + "`newman.Provider`" + `. El mensaje muestra la ruta completa.

Haz scoped también al que depende (` + "`New<Name>Scoped`" + `), o pasa el valor como
argumento al método que lo necesita.`},

	{Captive, Warning, "Un singleton retiene una factory", `
Un singleton que depende de una factory recibe una sola instancia y la
conserva toda su vida, aunque la factory existe para crear una nueva cada vez.

Si debe crear una por uso, pide ` + "`newman.Provider[T]`" + `; si una sola basta,
convierte la factory en singleton.`},

	{BadConfig, Error, "newman.yaml mal escrito", `
` + "`newman.yaml`" + ` no es YAML válido, le falta ` + "`version: 1`" + `, o una regla tiene una
clave desconocida, un patrón inválido o una vida que no existe. El mensaje
apunta a la línea.

Una regla tiene la forma:

` + "```yaml" + `
version: 1
rules:
  - funcs: "New*Client"                # patrón de path.Match; empieza con New
    packages: "example.com/app/..."   # opcional
    lifetime: singleton                # singleton, factory o scoped
` + "```"},

	{RuleConflict, Error, "Una función coincide con varias reglas", `
Una función que sigue una convención (` + "`New<Name>Singleton`" + `…) o que coincide
con dos reglas de ` + "`newman.yaml`" + ` tendría más de una vida, y newman no elige.

Ajusta los patrones para que cada función coincida con una sola regla, o
renombra la función.`},

	{UnusedRule, Warning, "Una regla de newman.yaml no coincide con nada", `
Ninguna función (regla ` + "`funcs`" + `) o ningún tipo (regla ` + "`structs`" + `) de los paquetes
escaneados coincide con el patrón. Suele ser
un error de escritura en el patrón, o un paquete que no está en los patrones
de newman.`},

	{Internal, Error, "Error interno de newman", `
newman encontró un estado que no debería ocurrir. Es un bug: repórtalo en
https://github.com/keltam-labs/newman/issues con el mensaje y, si puedes, el
código que lo produce.`},
}
