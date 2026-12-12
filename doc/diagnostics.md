# Diagnósticos de newman

Cada problema que newman reporta lleva un código estable al final de la
primera línea:

```
main.go:9:20: newman: no provider for *main.DB, required by parameter db of main.NewRepoFactory (NM401)
```

Un código no cambia de significado entre versiones. `newman -explain NM401`
muestra su explicación sin salir de la terminal, y `newman -json` entrega
los diagnósticos con su código y el enlace a esta página.

Este archivo se genera desde `internal/diag/codes.go`
(`go test ./internal/diag -update`).

| Código | Gravedad | Problema |
|---|---|---|
| [NM001](#nm001) | error | El código analizado no compila |
| [NM002](#nm002) | error | Ningún paquete coincide con los patrones |
| [NM003](#nm003) | error | No hay NewmanApplication ni NewmanScope |
| [NM004](#nm004) | error | El directorio de -out no tiene ningún paquete escaneado |
| [NM005](#nm005) | error | -out está en otro paquete que NewmanApplication |
| [NM006](#nm006) | error | El paquete de destino no se escaneó |
| [NM007](#nm007) | error | La salida no corresponde al paquete de destino |
| [NM101](#nm101) | error | El constructor no devuelve T ni (T, error) |
| [NM102](#nm102) | error | El constructor devuelve un newman.Provider |
| [NM103](#nm103) | error | El constructor devuelve un newman.All |
| [NM104](#nm104) | error | Función genérica o variádica |
| [NM105](#nm105) | error | NewmanApplication devuelve algo distinto de nada o error |
| [NM106](#nm106) | error | NewmanScope mal declarado |
| [NM107](#nm107) | error | NewmanApplication o NewmanScope declarado en varios paquetes |
| [NM108](#nm108) | error | Identificador reservado por el código generado |
| [NM109](#nm109) | error | Un tipo tiene el nombre de una variable del código generado |
| [NM110](#nm110) | error | Una regla structs coincide con un tipo que no puede ser módulo |
| [NM111](#nm111) | error | El constructor de un struct ya está declarado |
| [NM112](#nm112) | error | Tag newman inválido en un campo |
| [NM113](#nm113) | error | Init con una firma inválida |
| [NM201](#nm201) | error | Directiva desconocida |
| [NM202](#nm202) | error | Directiva mal escrita |
| [NM203](#nm203) | error | Directiva en un lugar que no le corresponde |
| [NM204](#nm204) | error | //newman:inject no corresponde a un parámetro |
| [NM205](#nm205) | error | //newman:eager fuera de un singleton |
| [NM206](#nm206) | warning | //newman:eager sin NewmanApplication (ya no se informa) |
| [NM207](#nm207) | error | //newman:arg mal usado |
| [NM208](#nm208) | error | //newman:bind mal usado |
| [NM301](#nm301) | error | NewmanScope fuera del paquete de salida |
| [NM302](#nm302) | error | Tipo no exportado de otro paquete |
| [NM303](#nm303) | error | Tipo de un paquete internal que el paquete de salida no puede importar |
| [NM304](#nm304) | error | Constructor en otro paquete main |
| [NM305](#nm305) | error | Constructor en un paquete internal que el paquete de salida no puede importar |
| [NM306](#nm306) | error | Constructor no exportado de otro paquete |
| [NM401](#nm401) | error | No hay proveedor para un tipo |
| [NM402](#nm402) | error | Solo hay proveedores con identificador |
| [NM403](#nm403) | error | No hay proveedor con ese identificador |
| [NM404](#nm404) | error | Varios proveedores para el mismo tipo |
| [NM405](#nm405) | error | Dependencia circular |
| [NM406](#nm406) | error | Una colección no puede tener módulos con argumentos |
| [NM407](#nm407) | error | El parámetro no coincide con los argumentos del módulo |
| [NM408](#nm408) | warning | Colección vacía |
| [NM409](#nm409) | error | La raíz no corresponde a un módulo del destino |
| [NM410](#nm410) | error | La clave de raíz coincide con varios tipos distintos |
| [NM501](#nm501) | error | Un módulo dura más que el scope del que depende |
| [NM502](#nm502) | warning | Un singleton retiene una factory |
| [NM601](#nm601) | error | newman.yaml mal escrito |
| [NM602](#nm602) | error | Una función coincide con varias reglas |
| [NM603](#nm603) | warning | Una regla de newman.yaml no coincide con nada |
| [NM901](#nm901) | error | Error interno de newman |

<a id="nm001"></a>

## NM001: El código analizado no compila

newman analiza los paquetes con el type checker de Go y no puede seguir si
alguno tiene errores de compilación, un import que no existe o un patrón que
no coincide con ningún directorio. El mensaje es el del compilador.

Corrígelo como harías con `go build`. El archivo generado por newman no
participa: newman lo deja fuera mientras analiza, así que un `newman_gen.go`
desactualizado no causa este error.

<a id="nm002"></a>

## NM002: Ningún paquete coincide con los patrones

Los patrones (por ejemplo `./...`) no encontraron paquetes de Go.

Ejecuta newman desde el directorio del módulo, o revisa los patrones y los
build tags que pasas con `-tags`.

<a id="nm003"></a>

## NM003: No hay NewmanApplication ni NewmanScope

newman escribe el archivo generado junto a `NewmanApplication`, el entry point
de la aplicación, o si no hay, junto a `NewmanScope`, y no encontró ninguno.

Declara `func NewmanApplication(...)` en el paquete main, o pasa `-out` para
elegir el paquete que recibe el archivo, por ejemplo en una librería sin entry
point.

<a id="nm004"></a>

## NM004: El directorio de -out no tiene ningún paquete escaneado

El archivo de `-out` tiene que ir en el directorio de uno de los paquetes que
newman analiza, porque pasa a formar parte de ese paquete.

Revisa la ruta, o incluye ese paquete en los patrones.

<a id="nm005"></a>

## NM005: -out está en otro paquete que NewmanApplication

El archivo generado declara `runApp`, que llama a `NewmanApplication` y que el
programa usa desde ese mismo paquete. Con `-out` en otro paquete, `runApp`
quedaría fuera de su alcance y el programa no compilaría.

Quita `-out` para generar junto a `NewmanApplication`, o pon la ruta en el
directorio de su paquete.

<a id="nm006"></a>

## NM006: El paquete de destino no se escaneó

El import path de `gen.Config.TargetPackage` tiene que corresponder a
un paquete escaneado. Incluye el paquete en los patrones de generación y
comprueba que sus archivos estén habilitados con los tags actuales.

<a id="nm007"></a>

## NM007: La salida no corresponde al paquete de destino

Con `TargetPackage`, el archivo indicado en `Output` debe estar
en el directorio del destino y tener un nombre distinto del archivo de
constructores compartido. Deja `Output` vacío para usar
`newman_gen.go` en el destino.

<a id="nm101"></a>

## NM101: El constructor no devuelve T ni (T, error)

Un constructor (`New<Name>Factory`, `New<Name>Singleton` o
`New<Name>Scoped`) provee un solo módulo: devuelve un valor, o un valor y un
`error`.

Si necesitas varios valores, declara un constructor por cada uno o agrúpalos
en un struct.

<a id="nm102"></a>

## NM102: El constructor devuelve un newman.Provider

newman crea los providers: un constructor devuelve el valor, y quien quiera
resolverlo más tarde pide `newman.Provider[T]` (o `Provider1`…`Provider3`)
como parámetro.

Devuelve `T` desde el constructor.

<a id="nm103"></a>

## NM103: El constructor devuelve un newman.All

newman reúne los módulos de un tipo en `newman.All[T]`; un constructor no
puede devolver uno.

Declara un constructor por elemento (con `//newman:named` para distinguirlos)
y pide `newman.All[T]` donde los necesites.

<a id="nm104"></a>

## NM104: Función genérica o variádica

newman tiene que saber al generar qué recibe y qué devuelve cada función. Un
constructor, `NewmanApplication` o `NewmanScope` no puede tener parámetros de
tipo ni un parámetro `...T`.

Declara un constructor por instancia del tipo genérico
(`func NewIntCacheSingleton() *Cache[int]`), y en lugar de `...T` recibe
un slice o un `newman.All[T]`.

<a id="nm105"></a>

## NM105: NewmanApplication devuelve algo distinto de nada o error

`runApp` llama a `NewmanApplication` y devuelve su error, si lo tiene.

Haz que devuelva `error` o nada.

<a id="nm106"></a>

## NM106: NewmanScope mal declarado

`NewmanScope` solo declara los valores que recibe cada scope: no devuelve
nada, sus parámetros no pueden ser `newman.Provider` ni `newman.All`, y cada
uno necesita su propio tipo, porque es el tipo lo que identifica el valor.

Para dos valores del mismo tipo base, declara un tipo para cada uno:
`type RequestID string`.

<a id="nm107"></a>

## NM107: NewmanApplication o NewmanScope declarado en varios paquetes

Un programa tiene un solo entry point y un solo scope.

Si los patrones escanean varios programas, limítalos al que quieres generar
(`./cmd/api/...`), o quita la declaración sobrante.

<a id="nm108"></a>

## NM108: Identificador reservado por el código generado

El archivo generado declara `runApp`, `newmanContainer`, `newmanClose`,
`newmanReplace`, `newmanReplacer`, `newmanReplacements`,
`newmanModules`, `newmanInstance`, `newmanBeginScope` y `newmanScope`
en el paquete de salida.

Renombra tu declaración.

<a id="nm109"></a>

## NM109: Un tipo tiene el nombre de una variable del código generado

Las funciones generadas declaran variables como `m`, `s`, `out`, `err`,
`r`, `v`, `p0` o `a0`. Un tipo del paquete de salida con uno de esos
nombres queda oculto por la variable justo donde el código generado tendría
que escribirlo, y el archivo no compilaría.

Renombra el tipo.

<a id="nm110"></a>

## NM110: Una regla structs coincide con un tipo que no puede ser módulo

Una regla `structs` de `newman.yaml` coincide con un tipo que no es un struct
(una interfaz, un tipo básico), con un alias o con un struct genérico. El
módulo de un struct `T` es `*T`, construido con sus campos.

Ajusta el patrón de la regla, o limítala con `packages`, para que solo
coincida con structs no genéricos.

<a id="nm111"></a>

## NM111: El constructor de un struct ya está declarado

newman genera el constructor `New<Tipo>` de cada módulo desde struct en
`newman_structs_gen.go`, en el paquete del tipo. Si el paquete ya declara una
función con ese nombre, las dos chocarían.

Borra la función, si es un constructor escrito a mano que newman ya
reemplaza, o ajusta la regla para que no coincida con el tipo y deja el
constructor como está.

<a id="nm112"></a>

## NM112: Tag newman inválido en un campo

Todos los campos de un módulo desde struct se inyectan. El tag `newman` solo
acepta dos formas:

```go
type UsersController struct {
	users   *UsersService
	db      *sql.DB  `newman:"replica"` // recibe el módulo con ese identificador
	metrics *Metrics `newman:"-"`       // no se inyecta
}
```

Un campo `newman.All[T]` recibe todos los módulos del tipo y no lleva
identificador.

<a id="nm113"></a>

## NM113: Init con una firma inválida

Si `*T` tiene un método `Init`, el constructor generado lo llama una vez
asignados los campos, para terminar de preparar el valor. Debe ser `Init()` o
`Init() error`; con error, el constructor devuelve `(*T, error)`.

Si el método no es eso, renómbralo.

<a id="nm201"></a>

## NM201: Directiva desconocida

Las directivas de newman son `//newman:named`, `//newman:inject`,
`//newman:eager`, `//newman:bind` y `//newman:arg`. El mensaje sugiere la
más parecida.

<a id="nm202"></a>

## NM202: Directiva mal escrita

La directiva tiene un número de argumentos que no le corresponde, un
identificador inválido (uno válido es una letra seguida de letras, dígitos,
`_`, `-` o `.`) o está repetida.

También cubre `// newman:...` con un espacio después de `//`: Go no lo trata
como directiva. Escríbela `//newman:...`.

<a id="nm203"></a>

## NM203: Directiva en un lugar que no le corresponde

Las directivas van en el comentario de documentación de un constructor, justo
encima de la función y sin una línea en blanco en medio. No se permiten en
métodos, en `NewmanScope` ni en funciones que no son constructores, y
`NewmanApplication` solo acepta `//newman:inject`.

<a id="nm204"></a>

## NM204: //newman:inject no corresponde a un parámetro

`//newman:inject <parámetro>=<nombre>` elige qué instancia con identificador
recibe un parámetro. El parámetro tiene que existir y tener nombre (un `_` no
se puede elegir), y no puede ser un `newman.All[T]`, que ya recibe todas las
instancias del tipo.

<a id="nm205"></a>

## NM205: //newman:eager fuera de un singleton

`//newman:eager` construye un singleton al arrancar. Una factory o un módulo
scoped no tienen un único valor que construir.

Quita la directiva, o convierte el constructor en `New<Name>Singleton`.

<a id="nm206"></a>

## NM206: //newman:eager sin NewmanApplication (ya no se informa)

Hasta v0.5, sin `NewmanApplication` nadie construía los singletons eager al
arrancar. Desde v0.6.0 el archivo generado declara `newmanStart`, que los
construye, para que lo llame el entry point del programa: newman ya no informa
este código, que queda reservado.

<a id="nm207"></a>

## NM207: //newman:arg mal usado

`//newman:arg` marca los parámetros que una factory recibe en cada llamada en
lugar de resolverlos. Solo vale en factories, admite hasta tres parámetros,
cada uno tiene que existir y aparecer una vez, y no se combina con
`//newman:inject` sobre el mismo parámetro ni con `//newman:bind`.

Si necesitas más de tres argumentos, agrúpalos en un struct.

<a id="nm208"></a>

## NM208: //newman:bind mal usado

`//newman:bind I` hace que el constructor provea además la interfaz `I`. `I`
tiene que ser un tipo de interfaz (no una restricción de tipos como
`comparable`), implementado por lo que devuelve el constructor y distinto de
ese tipo, y no se puede repetir. Se escribe como en Go, sin espacios; un tipo
genérico, con sus argumentos de tipo.

<a id="nm301"></a>

## NM301: NewmanScope fuera del paquete de salida

`newmanBeginScope` recibe los parámetros de `NewmanScope` y se genera en el
paquete de salida (el de `NewmanApplication`, o el de `-out`).

Mueve `NewmanScope` a ese paquete.

<a id="nm302"></a>

## NM302: Tipo no exportado de otro paquete

El código generado vive en el paquete de salida y tiene que escribir los tipos
de los módulos, de las colecciones, de los argumentos y de los parámetros de
`NewmanApplication`. Un tipo no exportado de otro paquete, o un campo o método
no exportado dentro de un tipo sin nombre, no se puede escribir desde ahí.

Exporta el tipo, o mueve el constructor al paquete de salida.

<a id="nm303"></a>

## NM303: Tipo de un paquete internal que el paquete de salida no puede importar

Go solo permite importar `a/b/internal/...` desde `a/b` y sus subpaquetes, y
el código generado tendría que escribir ese tipo.

Mueve el paquete de salida, o expón el tipo con un alias en un paquete que sí
pueda importar (`type Pool = pg.Pool`).

<a id="nm304"></a>

## NM304: Constructor en otro paquete main

Un paquete `main` no se puede importar, así que el código generado no puede
llamar a sus constructores.

Mueve el constructor a un paquete de librería, o limita los patrones al
programa que generas.

<a id="nm305"></a>

## NM305: Constructor en un paquete internal que el paquete de salida no puede importar

Go solo permite importar `a/b/internal/...` desde `a/b` y sus subpaquetes, y
el código generado tendría que llamar a ese constructor.

Mueve el constructor o el paquete de salida.

<a id="nm306"></a>

## NM306: Constructor no exportado de otro paquete

El código generado vive en el paquete de salida y no puede llamar a una
función no exportada de otro paquete.

Exporta el constructor, o muévelo al paquete de salida.

<a id="nm401"></a>

## NM401: No hay proveedor para un tipo

Un parámetro necesita un tipo que ningún constructor devuelve. newman no hace
*auto-binding*: si se pide una interfaz, algún constructor tiene que
devolverla o declararla con `//newman:bind`.

Las pistas del mensaje señalan los constructores de tipos parecidos (el mismo
tipo con o sin puntero, o uno que implementa la interfaz). Si no hay ninguno,
declara `New<Name>Factory` o `New<Name>Singleton` para ese tipo.

<a id="nm402"></a>

## NM402: Solo hay proveedores con identificador

El tipo tiene constructores con `//newman:named`, pero ninguno sin
identificador, que es el que recibe un parámetro sin `//newman:inject`.

Elige uno con `//newman:inject <parámetro>=<nombre>` en el consumidor (el
parámetro necesita un nombre), o declara un constructor sin `//newman:named`.

<a id="nm403"></a>

## NM403: No hay proveedor con ese identificador

`//newman:inject` pide un identificador que ningún constructor del tipo declara
con `//newman:named`. El mensaje lista los identificadores que existen.

Corrige el identificador, quita la directiva para recibir el proveedor por
defecto, o declara un constructor con ese `//newman:named`.

<a id="nm404"></a>

## NM404: Varios proveedores para el mismo tipo

Un tipo tiene a lo sumo un constructor por defecto, y cada identificador de
`//newman:named` lo usa un solo constructor del tipo. El mensaje lista todos.

Da un identificador a los demás con `//newman:named <nombre>`, o usa tipos
distintos para valores distintos.

<a id="nm405"></a>

## NM405: Dependencia circular

Los módulos se construyen antes que quienes los usan, y en un ciclo ninguno
puede ser el primero. El mensaje muestra el ciclo completo.

Rompe el ciclo extrayendo lo que ambos necesitan a un tercer módulo. Pedir un
`newman.Provider[T]` no lo rompe: un provider también cuenta como
dependencia, porque llamarlo desde el constructor que lo recibe construiría el
ciclo de todas formas.

<a id="nm406"></a>

## NM406: Una colección no puede tener módulos con argumentos

`newman.All[T]` construye todos los módulos del tipo, y una factory con
`//newman:arg` no se puede construir sin sus argumentos.

Quita esa factory de la colección (dale otro tipo), o pide sus providers por
separado.

<a id="nm407"></a>

## NM407: El parámetro no coincide con los argumentos del módulo

Una factory con `//newman:arg` se pide como `newman.Provider1[A, T]`…
`Provider3`, con sus argumentos en orden; una sin argumentos, como `T` o
`newman.Provider[T]`.

Ajusta el tipo del parámetro a lo que el mensaje indica.

<a id="nm408"></a>

## NM408: Colección vacía

Ningún módulo provee el tipo de un `newman.All[T]`, así que siempre llegará
vacío. Suele ser un tipo equivocado (con o sin puntero) o un constructor que
falta.

<a id="nm409"></a>

## NM409: La raíz no corresponde a un módulo del destino

Una clave de `gen.Config.Roots` debe identificar un módulo candidato
por su tipo con import paths completos y su identificador Newman (vacío para
el módulo por defecto). Corrige la clave o incorpora al destino el
constructor que provee el módulo.

<a id="nm410"></a>

## NM410: La clave de raíz coincide con varios tipos distintos

Tipos distintos pueden tener la misma representación textual, por ejemplo
structs sin nombre con campos no exportados de paquetes distintos. Usa un
tipo nombrado distinto o un identificador Newman para elegir el módulo.

<a id="nm501"></a>

## NM501: Un módulo dura más que el scope del que depende

Un singleton o `NewmanApplication` vive todo el proceso, y un valor scoped
existe una vez por scope: no puede depender de él, ni directamente ni a través
de una factory o de un `newman.Provider`. El mensaje muestra la ruta completa.

Haz scoped también al que depende (`New<Name>Scoped`), o pasa el valor como
argumento al método que lo necesita.

<a id="nm502"></a>

## NM502: Un singleton retiene una factory

Un singleton que depende de una factory recibe una sola instancia y la
conserva toda su vida, aunque la factory existe para crear una nueva cada vez.

Si debe crear una por uso, pide `newman.Provider[T]`; si una sola basta,
convierte la factory en singleton.

<a id="nm601"></a>

## NM601: newman.yaml mal escrito

`newman.yaml` no es YAML válido, le falta `version: 1`, o una regla tiene una
clave desconocida, un patrón inválido o una vida que no existe. El mensaje
apunta a la línea.

Una regla tiene la forma:

```yaml
version: 1
rules:
  - funcs: "New*Client"                # patrón de path.Match; empieza con New
    packages: "example.com/app/..."   # opcional
    lifetime: singleton                # singleton, factory o scoped
```

<a id="nm602"></a>

## NM602: Una función coincide con varias reglas

Una función que sigue una convención (`New<Name>Singleton`…) o que coincide
con dos reglas de `newman.yaml` tendría más de una vida, y newman no elige.

Ajusta los patrones para que cada función coincida con una sola regla, o
renombra la función.

<a id="nm603"></a>

## NM603: Una regla de newman.yaml no coincide con nada

Ninguna función (regla `funcs`) o ningún tipo (regla `structs`) de los paquetes
escaneados coincide con el patrón. Suele ser
un error de escritura en el patrón, o un paquete que no está en los patrones
de newman.

<a id="nm901"></a>

## NM901: Error interno de newman

newman encontró un estado que no debería ocurrir. Es un bug: repórtalo en
https://github.com/keltam-labs/newman/issues con el mensaje y, si puedes, el
código que lo produce.
