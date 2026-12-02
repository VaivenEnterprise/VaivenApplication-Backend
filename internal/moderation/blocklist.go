package moderation

// Categorías de contenido prohibido (POL-16).
const (
	CategorySexual  = "sexual"
	CategoryWeapons = "armas"
	CategoryDrugs   = "drogas"
	CategoryIllegal = "ilegal"
	// CategoryOffensive y CategoryDiscriminatory son las groserías e insultos y
	// el lenguaje denigrante por orientación, género, origen o discapacidad
	// (spec 025, fase 2, RF-26). En ellas también se buscan variantes
	// ofuscadas (RF-27).
	CategoryOffensive      = "ofensivo"
	CategoryDiscriminatory = "discriminatorio"
)

// categoryLabel es cómo se nombra la categoría en el motivo que ve la persona.
var categoryLabel = map[string]string{
	CategorySexual:         "contenido sexual",
	CategoryWeapons:        "armas",
	CategoryDrugs:          "drogas",
	CategoryIllegal:        "actividades ilegales",
	CategoryOffensive:      "lenguaje ofensivo",
	CategoryDiscriminatory: "lenguaje discriminatorio",
}

// obfuscatable son las categorías en las que se buscan variantes ofuscadas
// («pendejooo», «p3nd3jo», «p.e.n.d.e.j.o»). Las demás no: en ellas la forma
// canónica daría falsos positivos (p. ej. «xxx» → «x»).
var obfuscatable = map[string]bool{CategoryOffensive: true, CategoryDiscriminatory: true}

// blocklist son los términos y frases prohibidos por categoría (plan P-06,
// POL-16). Es una lista corta y revisable por el equipo: se escriben en
// minúsculas, con o sin acentos (se normalizan al cargar) y se buscan por
// palabra completa, así que "xxx" no bloquea "xxxl". Una frase se escribe con
// espacios. Se evitan palabras que también nombran herramientas u objetos
// comunes ("granada", "cristal", "pistola de calor").
var blocklist = map[string][]string{
	CategorySexual: {
		"porno", "pornografia", "pornografico", "pornografica", "xxx", "escort", "escorts",
		"prostitucion", "prostituta", "prostitutas", "nudes", "desnudos",
		"servicios sexuales", "sexo explícito", "contenido para adultos",
	},
	CategoryWeapons: {
		"pistola", "pistolas", "revólver", "rifle", "rifles", "fusil", "fusiles", "metralleta",
		"ak 47", "ar 15", "ak47", "ar15", "munición", "municiones", "explosivos", "dinamita",
		"bomba molotov", "arma de fuego", "armas de fuego", "silenciador para arma",
	},
	CategoryDrugs: {
		"droga", "drogas", "marihuana", "mariguana", "cannabis", "cocaína", "heroína",
		"metanfetamina", "metanfetaminas", "fentanilo", "lsd", "mdma", "éxtasis", "opio",
		"narcóticos", "hongos alucinógenos",
	},
	CategoryIllegal: {
		"mercancía robada", "objeto robado", "objetos robados", "producto robado", "productos robados",
		"artículo robado", "artículos robados", "documentos falsos", "documento falso",
		"identificación falsa", "licencia falsa", "pasaporte falso", "dinero falso", "billetes falsos",
		"tarjeta clonada", "tarjetas clonadas", "contrabando", "lavado de dinero",
		"tráfico de personas", "software pirata",
	},
	// Groserías e insultos de uso común en México (RF-26). Se dejan fuera
	// palabras con un uso legítimo frecuente en objetos (RF-28): «perra» y
	// «zorra» (animales), «pito» (silbato), «panocha» (dulce), «tortillera».
	CategoryOffensive: {
		"pendejo", "pendeja", "pendejos", "pendejas", "pendejada", "pendejadas",
		"pinche", "pinches", "chingar", "chinga", "chingas", "chingue", "chingues", "chingada", "chingadas",
		"chingado", "chingados", "chingadera", "chingaderas", "chingon", "chingona", "chingones", "chingonas",
		"chingadazo", "chinga tu madre", "verga", "vergas", "vergazo", "vergazos", "verguero",
		"puto", "puta", "putos", "putas", "putazo", "putazos", "putiza", "puta madre", "hijo de puta",
		"hija de puta", "hijos de puta", "hijueputa", "culero", "culera", "culeros", "culeras", "culo", "culos",
		"cabron", "cabrona", "cabrones", "cabronas", "cabronazo", "mamon", "mamona", "mamones", "mamonas",
		"mamada", "mamadas", "ojete", "ojetes", "mierda", "mierdas", "cagada", "cagadas", "cagar",
		"coño", "joder", "jodido", "jodida", "jodidos", "jodidas", "gilipollas", "malparido", "malparida",
		"estupido", "estupida", "estupidos", "estupidas", "idiota", "idiotas", "imbecil", "imbeciles",
		"tarado", "tarada", "tarados", "taradas", "ptm", "alv", "hdp", "ctm", "vrg",
	},
	// Insultos denigrantes por orientación, género, origen, clase o
	// discapacidad (RF-26).
	CategoryDiscriminatory: {
		"maricon", "maricones", "marica", "maricas", "joto", "jotos", "machorra", "machorras",
		"travelo", "travelos", "sidoso", "sidosa", "sidosos", "sudaca", "sudacas",
		"naco", "naca", "nacos", "nacas", "muerto de hambre", "muertos de hambre",
		"retrasado mental", "retrasada mental", "mongolito", "mongolita", "subnormal", "subnormales",
		"indio pata rajada",
	},
}

// exceptions son frases legítimas que contienen un término de la lista (p. ej.
// herramientas que se prestan): se ignoran antes de buscar.
var exceptions = []string{
	"pistola de calor", "pistola de silicón", "pistola de silicon", "pistola de pintura",
	"pistola de impacto", "pistola de clavos", "pistola de grapas", "pistola neumática",
	"pistola engrapadora", "pistola de agua", "pistola de juguete", "pistola de gravedad",
	// Usos legítimos de palabras de lenguaje ofensivo (spec 025, RF-28).
	"pinche de cocina", "pinches de cocina", "culo de botella",
}
