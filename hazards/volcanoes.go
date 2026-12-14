package hazards

// Volcano pins are summit locations for the map. They are not live alert levels.

type Volcano struct {
	Name  string  `json:"name"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Where string  `json:"where"`
}

func volcanoList() []Volcano {
	return []Volcano{
		{Name: "Mayon", Lat: 13.257, Lon: 123.685, Where: "Albay"},
		{Name: "Taal", Lat: 14.011, Lon: 120.998, Where: "Batangas"},
		{Name: "Kanlaon", Lat: 10.412, Lon: 123.132, Where: "Negros"},
		{Name: "Bulusan", Lat: 12.769, Lon: 124.056, Where: "Sorsogon"},
		{Name: "Pinatubo", Lat: 15.143, Lon: 120.350, Where: "Zambales"},
		{Name: "Hibok-Hibok", Lat: 9.203, Lon: 124.673, Where: "Camiguin"},
		{Name: "Parker", Lat: 6.113, Lon: 124.892, Where: "South Cotabato"},
		{Name: "Matutum", Lat: 6.367, Lon: 125.078, Where: "South Cotabato"},
		{Name: "Apo", Lat: 6.987, Lon: 125.271, Where: "Davao"},
		{Name: "Musuan", Lat: 7.877, Lon: 125.068, Where: "Bukidnon"},
		{Name: "Leonard Kniaseff", Lat: 7.382, Lon: 126.047, Where: "Davao de Oro"},
		{Name: "Ragang", Lat: 7.70, Lon: 124.50, Where: "Lanao"},
		{Name: "Makaturing", Lat: 7.647, Lon: 124.32, Where: "Lanao del Sur"},
		{Name: "Bud Dajo", Lat: 6.013, Lon: 121.057, Where: "Sulu"},
		{Name: "Cabalian", Lat: 10.287, Lon: 125.221, Where: "Southern Leyte"},
		{Name: "Biliran", Lat: 11.523, Lon: 124.535, Where: "Biliran"},
		{Name: "Banahaw", Lat: 14.066, Lon: 121.480, Where: "Laguna"},
		{Name: "Iriga", Lat: 13.457, Lon: 123.457, Where: "Camarines Sur"},
		{Name: "Isarog", Lat: 13.658, Lon: 123.373, Where: "Camarines Sur"},
		{Name: "Iraya", Lat: 20.467, Lon: 122.010, Where: "Batanes"},
		{Name: "Didicas", Lat: 19.077, Lon: 122.202, Where: "Babuyan Islands"},
		{Name: "Camiguin de Babuyanes", Lat: 18.830, Lon: 121.860, Where: "Babuyan Islands"},
		{Name: "Cagua", Lat: 18.222, Lon: 122.123, Where: "Cagayan"},
		{Name: "Smith", Lat: 19.536, Lon: 121.915, Where: "Babuyan Islands"},
		{Name: "Babuyan Claro", Lat: 19.523, Lon: 121.940, Where: "Babuyan Islands"},
	}
}
