package ui

// Servicios que no se instalan (webs y desarrollo a medida): se muestran en las pestañas del
// inicio y se cotizan por WhatsApp. Cambia aquí precios y textos.

type kv struct{ K, V string }

type webPlan struct {
	Tag, Name, Price, Days string
	Featured               bool
	Icon, Goal, GoalSub    string   // opción del asesor
	Why                    []string // por qué te sirve (asesor)
	Includes               []kv
}

type customPlan struct {
	ID, Family, Kind, Price, Per string
	Pitch                        string
	Icon, Goal, GoalSub          string
	Why                          []string
	Includes, Guarantees         []kv
}

var webPlans = []webPlan{
	{Tag: "Para empezar", Name: "Presencia", Price: "$600.000", Days: "7 días", Icon: "eye", Goal: "Que me encuentren", GoalSub: "Y me escriban por WhatsApp",
		Why:      []string{"Apareces en Google con tu dirección", "Botón directo a tu WhatsApp", "Hosting del primer año incluido"},
		Includes: []kv{{"Páginas", "1"}, {"Contacto y WhatsApp", "sí"}, {"Hosting", "1 año"}}},
	{Tag: "La más pedida", Name: "Negocio", Price: "$1.200.000", Days: "15 días", Featured: true, Icon: "list", Goal: "Que vean lo que ofrezco", GoalSub: "Productos o servicios",
		Why:      []string{"Muestras tus productos o servicios", "Hasta 5 páginas", "Dominio y hosting del primer año"},
		Includes: []kv{{"Páginas", "hasta 5"}, {"Catálogo", "sí"}, {"Dominio y hosting", "1 año"}}},
	{Tag: "Para vender", Name: "Tienda", Price: "$2.200.000", Days: "30 días", Icon: "cart", Goal: "Que me compren en línea", GoalSub: "Pedidos y pagos",
		Why:      []string{"Tus clientes piden y pagan en línea", "Catálogo que tú mismo actualizas", "Dominio y hosting del primer año"},
		Includes: []kv{{"Catálogo con pedidos", "sí"}, {"Pagos en línea", "sí"}, {"Dominio y hosting", "1 año"}}},
}

var customPlans = []customPlan{
	{ID: "sistema", Family: "Sistema", Kind: "a medida", Price: "$2.500.000", Per: "+ $250.000 al mes", Icon: "cog", Goal: "Un sistema para mi empresa", GoalSub: "Procesos propios",
		Why:        []string{"Hecho para cómo trabaja tu empresa", "Hosting, ayuda y cambios incluidos", "Si te vas, te entregamos tus datos"},
		Pitch:      "Un sistema hecho para cómo trabaja tu empresa, sobre nuestra base probada.",
		Includes:   []kv{{"Implementación", "sobre base propia"}, {"Hosting", "incluido"}, {"Cambios menores", "incluidos"}},
		Guarantees: []kv{{"Si cancelas", "te entregamos tus datos"}, {"Permanencia", "sin mínimo"}}},
	{ID: "tiquetera", Family: "Tiquetera", Kind: "eventos", Price: "$1.500.000", Per: "+ comisión por boleta", Icon: "ticket", Goal: "Vender boletas", GoalSub: "Para eventos",
		Why:        []string{"Vendes boletas en línea", "Entrada con código QR", "Servidor incluido"},
		Pitch:      "Vende boletas en línea y controla la entrada con código QR.",
		Includes:   []kv{{"Venta en línea", "sí"}, {"Control de acceso", "QR"}, {"Servidor", "incluido"}},
		Guarantees: []kv{{"Si cancelas", "te entregamos tus datos"}, {"Permanencia", "por evento"}}},
}

// softwareExtras es el recuadro "Opcional" de los programas pagos.
var softwareExtras = []kv{{"Equipo adicional", "+$300.000"}}

// compareRows es la comparación completa del asesor: Programas / Páginas web / A medida.
var compareRows = []struct {
	K string
	V [3]string
}{
	{"Pago", [3]string{"Una vez", "Una vez", "Inicial + mensual"}},
	{"¿Quién lo instala?", [3]string{"Tú, con la guía", "Nosotros", "Nosotros"}},
	{"Ayuda", [3]string{"Por WhatsApp", "30 días", "Siempre incluida"}},
	{"Mejoras", [3]string{"Llegan solas, gratis", "—", "Siempre"}},
	{"¿Queda tuyo?", [3]string{"Sí", "Sí", "Tus datos, siempre"}},
	{"Ideal para", [3]string{"Tiendas y negocios con caja", "Conseguir clientes nuevos", "Procesos propios"}},
}
