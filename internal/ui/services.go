package ui

// Servicios que no se instalan (webs y desarrollo a medida): se muestran en las pestañas del
// inicio y se cotizan por WhatsApp. Cambia aquí precios y textos.

type kv struct{ K, V string }

type webPlan struct {
	Tag, Name, Price, Days string
	Featured               bool
	Includes               []kv
}

type customPlan struct {
	ID, Family, Kind, Price, Per string
	Pitch                        string
	Includes, Guarantees         []kv
}

var webPlans = []webPlan{
	{Tag: "Para empezar", Name: "Presencia", Price: "$600.000", Days: "7 días",
		Includes: []kv{{"Páginas", "1"}, {"Contacto y WhatsApp", "sí"}, {"Hosting", "1 año"}}},
	{Tag: "La más pedida", Name: "Negocio", Price: "$1.200.000", Days: "15 días", Featured: true,
		Includes: []kv{{"Páginas", "hasta 5"}, {"Catálogo", "sí"}, {"Dominio y hosting", "1 año"}}},
	{Tag: "Para vender", Name: "Tienda", Price: "$2.200.000", Days: "30 días",
		Includes: []kv{{"Catálogo con pedidos", "sí"}, {"Pagos en línea", "sí"}, {"Dominio y hosting", "1 año"}}},
}

var customPlans = []customPlan{
	{ID: "sistema", Family: "Sistema", Kind: "a medida", Price: "$2.500.000", Per: "+ $250.000 al mes",
		Pitch:      "Un sistema hecho para cómo trabaja tu empresa, sobre nuestra base probada.",
		Includes:   []kv{{"Implementación", "sobre base propia"}, {"Hosting", "incluido"}, {"Cambios menores", "incluidos"}},
		Guarantees: []kv{{"Si cancelas", "te entregamos tus datos"}, {"Permanencia", "sin mínimo"}}},
	{ID: "tiquetera", Family: "Tiquetera", Kind: "eventos", Price: "$1.500.000", Per: "+ comisión por boleta",
		Pitch:      "Vende boletas en línea y controla la entrada con código QR.",
		Includes:   []kv{{"Venta en línea", "sí"}, {"Control de acceso", "QR"}, {"Servidor", "incluido"}},
		Guarantees: []kv{{"Si cancelas", "te entregamos tus datos"}, {"Permanencia", "por evento"}}},
}

// promo es el espacio de oferta bajo el saludo del inicio. Déjalo en nil para quitarlo.
var promo = &struct{ Badge, Title, Text, Button, Message string }{
	Badge:   "-15%",
	Title:   "Descuento de lanzamiento",
	Text:    "15% menos en cualquier programa pagando este mes. Te lo activamos el mismo día.",
	Button:  "Lo quiero",
	Message: "Hola, quiero el descuento de lanzamiento de 15%.",
}
