package roommatch

import "strings"

// class says what a phrase does in an offer.
type class int

const (
	unknown class = iota // a word we cannot read
	filler               // carries no promise: articles, "room rate", board, amenities
	and                  // joins two promises
	number
	or         // also "|" and "/"
	stop       // punctuation inside a sentence
	not        // denies something in its clause; "after": only what follows it
	hedge      // the sentence promises nothing: some rooms, on request, not guaranteed
	onOffer    // makes an extra bed something to ask for
	bedKind    // value: the kind, plus "bed" or "beds" when the phrase says so
	bedWord    // value: "bed" or "beds"
	bedTopic   // "bed type", which names no bed
	roomTopic  // "room category", with the grade after it
	oddBed     // a bed the rules do not compare; value "extra" when it can be a term
	place      // what a view can be of
	viewWord   // needs a place next to it, or after it when the value is "overlooking"
	view       // value: a whole view in one phrase
	partly     // "partial sea view"
	unit       // value: the kind of unit
	bedroom    // needs a number before it
	chambre    // a room, or with a number before it a bedroom
	bathroom   // value: private or shared
	grade      // value: the grade
	access     // value: what is accessible
	smoking    // value: yes or no
	feature    // value: the feature
	guests     // value: the number of guests the word stands for
	atMost     // "sleeps", needs a number after it
	upTo       // like atMost, but the number must be followed by "persons"
	persons    // after a number
	metres     // square metres, after a number
	feet       // square feet, after a number
	outdoors   // a size next to it is not the room's
	translated // value: the English word for a word of the hotel's own
)

// lexicon lists every phrase the matcher can read, in lower case and without
// accents. The longest phrase wins. A plural that only adds an "s" need not be
// listed. A word left out is safe: in a name it leads to "not sure".
var lexicon = []struct {
	class   class
	value   string
	phrases string
}{
	{filler, "", "the, a, an, in, at, of, for, to, on, over, from, by, le, la, les, l, de, du, des, d, sur, un, une, au, aux, der, die, das, den, dem, auf, aufs, ein, eine, im, het, een, op, van, voor, el, los, las, para, del, al, il, lo, gli, i, da, di, per, sul, do, na, som, av, till, mot"},
	{and, "", "and, with, plus, et, avec, und, mit, met, en, y, con, e, ja, com, och, med"},
	{filler, "", "room rate, room only, bed count, nombre de lit, sankyjen maara, number of bed, size, sized, only"},
	{filler, "", "breakfast, breakfast included, free breakfast, breakfast buffet, petit dejeuner, petit dejeuner inclus, petit dejeuner compris, fruhstuck, inklusive fruhstuck, inkl fruhstuck, ontbijt, inclusief ontbijt, ontbijt inbegrepen, desayuno, desayuno incluido, colazione, colazione inclusa, aamiainen, aamiainen sisaltyy, sisaltaa aamiaisen, pequeno almoco, cafe da manha, frukost, frukost ingar, half board, full board, all inclusive, non refundable, nonrefundable, refundable, free cancellation, pay at property"},
	{filler, "", "flat screen, flat panel, refrigerator, fridge, mini fridge, microwave, minibar, air conditioning, air conditioned, wifi, free wifi, wi fi, free wi fi, tv, comfort bedding, spacious, cosy, cozy, beautiful, charming, comfortable"},
	{number, "1", "one, yksi, um, uma, ett"},
	{number, "2", "two, deux, zwei, twee, dos, due, kaksi, dois, duas, tva"},
	{number, "3", "three, trois, drei, drie, tres, tre, kolme"},
	{number, "4", "four, quatre, vier, cuatro, quattro, nelja, quatro, fyra"},
	{number, "5", "five, cinq, funf, vijf, cinco, cinque, viisi, fem"},
	{number, "6", "six, sechs, zes, seis, sei, kuusi, sex"},
	{or, "", "or, ou, oder, o, u, tai, eller"},
	{not, "", "no, not, nicht, niet, ei, nao, inte"},
	{not, "after", "without, sans, pas de, ohne, kein, keine, zonder, geen, sin, senza, ilman, sem, utan, ingen"},
	{hedge, "", "some, certain, most, may, might, on request, upon request, several, optional, certaines, sur demande, einige, auf anfrage, sommige, op aanvraag, alguna, algunas, bajo peticion, alcune, su richiesta, joissakin, pyynnosta, algun, alguns, sob consulta, vissa, pa begaran"},
	{hedge, "", "not guaranteed, cannot be guaranteed, can not be guaranteed, not be guaranteed, cannot guarantee, no guarantee, not guarantee, subject to availability, based on availability, depending on availability, upon availability, may vary, non garanti, non garantie, pas garanti, pas garantie, selon disponibilite, nicht garantiert, nicht garantieren, nach verfugbarkeit, niet gegarandeerd, niet garanderen, no garantizado, no garantizada, no se garantiza, segun disponibilidad, non garantito, non garantita, secondo disponibilita, ei taata, ei voida taata, nao garantido, nao garantida, sujeito a disponibilidade, inte garanteras, garanteras inte, i man av tillgang"},
	{onOffer, "", "available, charge, surcharge, fee"},

	{bedTopic, "bed type", "bed type, bed preference, bed configuration, bedding, type de lit, bettentyp, bedtype, tipo de cama, tipo di letto, vuodetyyppi, sangtyp"},
	{roomTopic, "", "room category, room type, room class, room grade, category"},
	{bedWord, "bed", "bed, lit, bett, cama, letto, sanky, sang"},
	{bedWord, "beds", "betten, bedden, letti, sankya, sangar"},
	{bedKind, "king", "king, king size, king sized, kingsize"},
	{bedKind, "king bed", "kingbed, tres grand lit, suuri parisanky, kingsize bett, kingsize bed"},
	{bedKind, "queen", "queen, queen size, queen sized, queensize, quee"},
	{bedKind, "queen bed", "queenbed, keskisuuri parisanky, keskisuurta parisankya, queensize bett"},
	// Sellers use "grand lit" for a queen bed, others for any double one.
	{bedKind, "grand-lit bed", "grand lit"},
	{bedKind, "double", "double, doppelzimmer, tweepersoonskamer, doble, doppia, matrimonio, de matrimonio, matrimoniale, matrimoniali, duplo, dupla, de casal, dubbelrum, kahden hengen, doppel"},
	{bedKind, "double bed", "full bed, full size bed, taysikokoinen sanky, parisanky, doppelbett, tweepersoonsbed, dubbelsang, lit deux places, lit 2 place"},
	{bedKind, "double beds", "taysikokoista sankya, parisankya, doppelbetten, tweepersoonsbedden, dubbelsangar"},
	{bedKind, "twin", "twin, zweibettzimmer, dos camas, deux lit, twee bedden, due letti, tvabaddsrum, jumeaux"},
	{bedKind, "twin bed", "single bed, lit simple, lit 1 place, lit une place, einzelbett, eenpersoonsbed, cama individual, letto singolo, yhden hengen sanky, cama de solteiro, enkelsang"},
	{bedKind, "twin beds", "lits jumeaux, letti singoli, einzelbetten, eenpersoonsbedden, yhden hengen sankya, enkelsangar, camas individuales"},
	{oddBed, "futon", "futon, bunk, bunk bed, daybed, day bed, murphy bed, wall bed, trundle, trundle bed"},
	{oddBed, "extra", "extra bed, rollaway, rollaway bed"},
	{bedKind, "sofa bed", "sofa bed, sofabed, sleeper sofa, sofa sleeper, pull out sofa, single sofa bed, full sofa bed, canape lit, canape convertible, schlafsofa, schlafcouch, slaapbank, sofa cama, divano letto, vuodesohva, baddsoffa"},

	{place, "sea", "sea, ocean, mer, meer, zee, mar, mare, meri, merelle, hav, havet"},
	{place, "seafront", "oceanfront, ocean front, sea front, seafront"},
	{place, "beach", "beach, plage, strand, playa, spiaggia, ranta, praia"},
	{place, "city", "city, ville, stadt, stad, ciudad, citta, kaupunki, kaupungille, cidade"},
	{place, "garden", "garden, jardin, garten, tuin, giardino, puutarha, puutarhaan, jardim, tradgard"},
	{place, "courtyard", "courtyard, inner courtyard, interior courtyard, cour, cour interieure, innenhof, hof, binnenplaats, patio interior, cortile, sisapiha, sisapihalle, innergard"},
	{place, "street", "street, rue, strasse, straat, calle, strada, katu, kadulle, rua, gata"},
	{place, "lake", "lake, lac, meren, lago, jarvi, jarvelle, sjo, see"},
	{place, "river", "river, riviere, fleuve, fluss, rivier, rio, fiume, joki, joelle, flod"},
	{place, "mountain", "mountain, montagne, berg, bergen, montana, montagna, vuori, vuorille, montanha"},
	{place, "park", "park, parc, parque, parco, puisto, puistoon"},
	{place, "pool", "pool, piscine, zwembad, piscina, uima allas"},
	{place, "harbour", "harbour, harbor, marina, port, hafen, haven, puerto, porto, satama, hamn"},
	{place, "bay", "bay, baie, bucht, bahia, baia, lahti"},
	{place, "lagoon", "lagoon, lagune, laguna, lagon"},
	{place, "skyline", "skyline"},
	{place, "waterfront", "water front, waterfront"},
	{viewWord, "view", "view, vue, vista, uitzicht, blick, ausblick, aussicht, nakoala, utsikt, facing"},
	{viewWord, "overlooking", "overlooking, overlook, donnant, uitkijkend, met uitzicht"},
	{view, "sea", "meerblick, zeezicht, merinakoala, havsutsikt, oceanview, seaview"},
	{view, "city", "stadtblick, stadsutsikt, stadszicht, kaupunkinakoala, cityview"},
	{view, "garden", "gartenblick, tuinzicht, puutarhanakoala, gardenview"},
	{view, "mountain", "bergblick"},
	{view, "lake", "seeblick, jarvinakoala"},
	{view, noWindow, "no window, without window, without a window, windowless, sans fenetre, ohne fenster, fensterlos, zonder raam, sin ventana, senza finestra, ilman ikkunaa, ikkunaton, sem janela, utan fonster"},
	{partly, "", "partial, limited, side, lateral, laterale, partielle, partiel, parcial, parziale, teilweise, seitlich, gedeeltelijk, osittainen, delvis"},

	{unit, "room", "room, guestroom, zimmer, kamer, habitacion, huone, rum, quarto, stanza"},
	{unit, "suite", "suite, sviitti, svit"},
	{unit, "studio", "studio, monolocale, estudio, ateljee, studio apartment, studio apartement"},
	{unit, "apartment", "apartment, appartement, appartamento, apartamento, huoneisto, lagenhet, flat, condo, ferienwohnung"},
	{unit, "villa", "villa, huvila"},
	{unit, "shared", "dorm, dormitory, mixed dorm, mixed dormitory, shared room, dortoir, schlafsaal, slaapzaal, makuusali, sovsal, dormitorio compartido, dormitorio condiviso"},
	{translated, "living room", "living room, sitting room, salon, wohnzimmer, woonkamer, sala de estar, soggiorno, olohuone, vardagsrum"},
	{translated, "dining room", "dining room"},
	{translated, "family", "family, familiale, familial, familienzimmer, familiekamer, perhehuone, familiar, famigliare, familjerum"},
	{bedroom, "", "bedroom, schlafzimmer, slaapkamer, dormitorio, camera da letto, camere da letto, makuuhuone, makuuhuonetta, sovrum, chambre a coucher"},
	{chambre, "", "chambre, camera, camere"},
	{bathroom, "private", "private bathroom, bathroom private, ensuite, en suite, ensuite bathroom, en suite bathroom, own bathroom, attached bathroom, private bath, salle de bain privee, salle de bain privative, eigenes bad, eigenes badezimmer, eigen badkamer, bano privado, bagno privato, oma kylpyhuone, banheiro privativo, eget badrum"},
	{bathroom, "shared", "shared bathroom, bathroom shared, shared bath, salle de bain commune, salle de bain partagee, gemeinschaftsbad, gedeelde badkamer, gemeenschappelijke badkamer, bano compartido, bagno in comune, bagno condiviso, yhteinen kylpyhuone, jaettu kylpyhuone, banheiro compartilhado, delat badrum"},

	{grade, "standard", "standard, estandar, standaard, standardzimmer, standaardkamer"},
	{grade, "classic", "classic, classique, clasica, clasico, classica, classico, klassisch, klassiek"},
	{grade, "superior", "superior, superieur, superieure, superiore, superiorzimmer"},
	{grade, "deluxe", "deluxe, de luxe, luxe, deluxezimmer"},
	{grade, "luxury", "luxury, luxus, lujo, lusso"},
	{grade, "premium", "premium"},
	{grade, "premier", "premier"},
	{grade, "executive", "executive, ejecutiva, executivo"},
	{grade, "club", "club, club level"},
	{grade, "comfort", "comfort, confort, komfort, komfortzimmer"},
	{grade, "economy", "economy, economique, economica, budget"},
	{grade, "basic", "basic"},
	{grade, "privilege", "privilege"},
	{grade, "prestige", "prestige"},
	{grade, "signature", "signature"},
	{grade, "traditional", "traditional, traditionnelle"},
	{grade, "junior", "junior"},
	{grade, "grand", "grand, grande"},
	{grade, "presidential", "presidential, presidentielle, presidencial, presidenziale"},

	{access, "yes", "accessible, disability access, disabled access, disabled, handicap, handicapped, wheelchair, wheelchair accessible, disability, ada, pmr, mobilite reduite, barrierefrei, behindertengerecht, rolstoeltoegankelijk, mindervaliden, adaptada, adaptada discapacitado, para discapacitado, disabili, per disabili, esteeton, liikuntaesteisille, acessivel, handikappanpassat"},
	{access, "no", "not accessible, not wheelchair accessible, not suitable for wheelchair, not adapted for wheelchair, nicht barrierefrei, non accessible"},
	{access, "mobility", "mobility, mobility access, mobility accessible, accessible mobility"},
	{access, "hearing", "hearing, hearing access, hearing accessible, hearing impaired"},
	{access, "roll-in shower", "roll in shower, douche a l italienne accessible"},
	{access, "transfer shower", "transfer shower"},
	{smoking, "no", "non smoking, no smoking, nonsmoking, smoke free, smoking is not allowed, smoking is not permitted, smoking not allowed, smoking not permitted, smoking is prohibited, non fumeur, nichtraucher, nichtraucherzimmer, rookvrij, niet roken, no fumador, no fumadores, non fumatori, non fumatore, savuton, nao fumante, nao fumador, rokfri, rokfritt"},
	{smoking, "yes", "smoking, smoking allowed, smoking is allowed, smoking permitted, smoking is permitted, fumeur, raucher, raucherzimmer, roken toegestaan, fumador, fumadores, fumatori, tupakointi sallittu, fumante, rokning tillaten"},

	{feature, "balcony", "balcony, balcon, balkon, balcone, parveke, parvekkeella, varanda, balkong"},
	{feature, "terrace", "terrace, terrasse, terras, terraza, terrazza, terassi, terraco, terrass"},
	{feature, "jetted tub", "jetted tub, jacuzzi, whirlpool, hot tub, whirlpool tub, jetted bathtub, spa bath, hydromassage, poreallas, bubbelpool"},
	{feature, "fireplace", "fireplace, cheminee, kamin, open haard, chimenea, camino, takka, lareira, oppen spis"},
	{feature, "kitchen", "kitchen, kitchenette, cuisine, kuche, kochnische, keuken, cocina, cucina, angolo cottura, keittio, keittionurkkaus, cozinha, kok, pentry"},
	{feature, "private pool", "private pool, own pool, piscine privee, privater pool, eigener pool, prive zwembad, piscina privada, piscina privata, oma uima allas, egen pool"},
	{feature, "corner", "corner, d angle, eckzimmer, hoekkamer, esquina, angolo, kulmahuone, hornrum"},

	{guests, "1", "single, einzelzimmer, eenpersoonskamer, chambre simple, individual, singola, yhden hengen, solteiro, enkelrum"},
	{guests, "3", "triple, dreibettzimmer, driepersoonskamer, tripla, kolmen hengen, triplo, trebaddsrum"},
	{guests, "4", "quadruple, quad, vierbettzimmer, vierpersoonskamer, cuadruple, quadrupla, neljan hengen, fyrbaddsrum"},
	{atMost, "", "sleep, sleep up to, maximum occupancy, max occupancy, occupancy max"},
	{upTo, "", "up to, maximum, max, jusqu a, bis zu, tot, maximaal, hasta, maximo, fino a, massimo, enintaan, ate, upp till"},
	{persons, "", "person, people, guest, adult, pax, personne, personen, persona, persone, hengelle, henkilolle, pessoa, personer"},
	{metres, "", "m2, sqm, sq m, square meter, square metre, metre carre, quadratmeter, qm, vierkante meter, metro cuadrado, metri quadrati, metri quadri, mq, neliometria, nelio, neliota, metro quadrado, kvm, kvadratmeter"},
	{feet, "", "sq ft, sqft, square feet, square foot, square ft, sq feet, ft2, sf, pieds carre, pies cuadrado, piedi quadrati"},
	{outdoors, "", "outdoor, outside, meeting, lounge, lobby, gym, restaurant"},
}

const noWindow = "no window"

type entry struct {
	class class
	value string
}

// longest is the number of words in the longest phrase.
var phrases, longest = buildPhrases()

func buildPhrases() (map[string]entry, int) {
	out, most := map[string]entry{}, 0
	for _, line := range lexicon {
		for _, phrase := range strings.Split(line.phrases, ", ") {
			var words []string
			for _, t := range split(phrase) {
				words = append(words, t.word)
			}
			out[strings.Join(words, " ")] = entry{line.class, line.value}
			most = max(most, len(words))
		}
	}
	return out, most
}
