package gtfs

// Exemplo é um GTFS pequeno, inventado, usado nos testes deste pacote e do
// planejador de rotas. Não é dado real e não é usado pelo servidor.
//
//	Ônibus 8000-10 (a cada 10 min, 06h às 10h, dias úteis): A -> B -> C
//	Metrô L1 (07:00, 07:05 e 07:10, dias úteis):            M1 -> M2 -> M3
//
// C e M1 ficam a ~100 m um do outro (dá para baldear a pé).
var Exemplo = map[string]string{
	"agency.txt": "agency_id,agency_name,agency_url,agency_timezone\n1,Teste,http://x,America/Sao_Paulo\n",
	"stops.txt": "\ufeffstop_id,stop_name,stop_desc,stop_lat,stop_lon\n" +
		"A,Parada A,Rua A,-23.5500,-46.6400\n" +
		"B,Parada B,Rua B,-23.5500,-46.6300\n" +
		"C,Parada C,Rua C,-23.5500,-46.6200\n" +
		"M1,Estação Um,,-23.5509,-46.6200\n" +
		"M2,Estação Dois,,-23.5400,-46.6100\n" +
		"M3,Estação Três,,-23.5300,-46.6000\n",
	"routes.txt": "route_id,agency_id,route_short_name,route_long_name,route_type,route_color,route_text_color\n" +
		"8000-10,1,8000-10,Term. A - Term. C,3,,\n" +
		"L1,1,L1,Azul,1,0455A1,FFFFFF\n",
	"calendar.txt": "service_id,monday,tuesday,wednesday,thursday,friday,saturday,sunday,start_date,end_date\n" +
		"U,1,1,1,1,1,0,0,20260101,20271231\n" +
		"D,0,0,0,0,0,0,1,20260101,20271231\n",
	"calendar_dates.txt": "service_id,date,exception_type\nU,20261225,2\nD,20261225,1\n",
	"trips.txt": "route_id,service_id,trip_id,trip_headsign,direction_id,shape_id\n" +
		"8000-10,U,8000-10-0,Term. C,0,s1\n" +
		"L1,U,L1-a,Estação Três,0,\n" +
		"L1,U,L1-b,Estação Três,0,\n" +
		"L1,U,L1-c,Estação Três,0,\n",
	"stop_times.txt": "trip_id,arrival_time,departure_time,stop_id,stop_sequence\n" +
		"8000-10-0,06:00:00,06:00:00,A,1\n" +
		"8000-10-0,,,B,2\n" +
		"8000-10-0,06:10:00,06:10:00,C,3\n" +
		"L1-a,07:00:00,07:00:00,M1,1\nL1-a,07:02:00,07:02:30,M2,2\nL1-a,07:05:00,07:05:00,M3,3\n" +
		"L1-b,07:05:00,07:05:00,M1,1\nL1-b,07:07:00,07:07:30,M2,2\nL1-b,07:10:00,07:10:00,M3,3\n" +
		"L1-c,07:10:00,07:10:00,M1,1\nL1-c,07:12:00,07:12:30,M2,2\nL1-c,07:15:00,07:15:00,M3,3\n",
	"frequencies.txt": "trip_id,start_time,end_time,headway_secs\n8000-10-0,06:00:00,10:00:00,600\n",
	"shapes.txt": "shape_id,shape_pt_lat,shape_pt_lon,shape_pt_sequence\n" +
		"s1,-23.5500,-46.6200,3\ns1,-23.5500,-46.6400,1\ns1,-23.5500,-46.6300,2\n",
}
