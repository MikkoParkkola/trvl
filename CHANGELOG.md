# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- `trvl optimize` keeps fares with a short change when it weighs nearby dates and airports. It now asks Kiwi only for trips without a change between separate tickets. Before, it took every change for two separate tickets and dropped fares with less than three hours between flights, which could leave a route without any (MIK-11663).
- City codes such as LON, NYC or PAR work in `trvl airports`, which found nothing for them, and in the comparison of nearby dates in `trvl optimize`, which dropped every fare because a fare names the airport and not the city. The flights of an option then name the real airports, if the fare tells which of them are the way back (MIK-11663).

## [1.44.0] - 2027-01-02

### Security

- The HTTP server refuses to start when `--oauth-introspection-url` is not `https://`, because each caller's token is sent there. Plain `http://` still works to the same machine. It also no longer follows redirects from that address, which would send the token on (MIK-12082).
- A Go program that embeds the HTTP server with an introspection address but no audience or public URL now gets an error at start instead of a log line. Without an audience the server accepted tokens meant for other services. A program that uses `mcp.HTTPAuth` in a server of its own gets the same rule: with an unsafe setup it refuses OAuth tokens. The `trvl` command already refused this (MIK-12082).

### Added

- `trvl optimize` and `optimize_booking` move the outbound and the return date each on its own, up to three days, and weigh nearby airports on all those days, also when the return lands at another one than the outbound left from. It sends Kiwi up to two extra requests. On 200 recorded 2022 trips the cheapest one was found in 65 % instead of 50 %, and the average extra cost fell from 12.1 % to 5.5 %. This search leaves out trips with a change under three hours, because Kiwi does not say whether the flights are on one ticket, and trips home from another airport on the day of landing (MIK-11663).
- New York's JFK, LaGuardia and Newark, and San Francisco and Oakland, count as nearby airports of each other (MIK-11663).

### Changed

- An option of `trvl optimize` with a return lists the flight back as a leg of its own. Its price is 0 and its note says that the fare is in the way out (MIK-11663).

### Fixed

- `trvl optimize` counts the ground transfer to a nearby airport, and a train or ferry it offers instead of a flight, both ways on a return trip. It counted one way, so those options looked cheaper than they are. A transfer at the destination is no longer listed twice (MIK-11663).
- When the return flies with another airline than the outbound, `trvl optimize` adds the dearer bag fee of the two. It used the outbound airline only (MIK-11663).
- The flight leg of a return trip in `trvl optimize` shows the minutes of that direction. It showed both directions together (MIK-11663).
- The bus from Rome Fiumicino to Ciampino counts as 6 euros, not free (MIK-11663).
- Hotel rates read through a SerpAPI key say "breakfast included" only when the seller does. "No breakfast" and "breakfast available for a fee" used to count as included. trvl now also reads the breakfast flag and the list of inclusions SerpAPI sends with each rate, and no longer copies a seller's general benefits text to every rate. Also, `board` uses the same words as the other sources, such as `breakfast_included` instead of `breakfast included` (MIK-12060).

## [1.43.0] - 2027-01-02

### Changed

- A hotel search asks Google Hotels for 3 result pages instead of 9. The other 6 came from Google's two other sort orders, which returned nearly the same hotels: in tests they added 7 of 47 in Lisbon and 2 of 27 in Tampere, none cheaper. This also sends Google fewer requests, which it limits (MIK-11819).
- A hotel search looks up room prices only for hotels where a source can answer: those with a Booking.com page, those with a Google Maps ID when a SerpAPI key is set, or any of them with a relay set in `GOOGLE_HOTELS_DETAIL_API_BASE`. It stops 9 seconds after the search began, so rooms that arrive later, which can happen with a SerpAPI key, are missing from the list. Without any of these it used to spend about 5 seconds and find nothing. `trvl rooms` still tries every source (MIK-11819).

### Fixed

- A hotel search no longer loses every hotel when Google hangs. Once another source has matching hotels, Google gets 12 seconds, and the result then says that Google ran out of time. Before, the search ran for 60 seconds and then failed (MIK-11819).
- When Google refuses a hotel search, that search no longer asks for room prices through a relay set with `GOOGLE_HOTELS_DETAIL_API_BASE` (MIK-11819).

## [1.42.1] - 2027-01-02

### Fixed

- Kiwi flights that may be on separate tickets now say when there is less than three hours to change, with the airport and the time. A Kiwi round trip with a change only on the way back carries the separate-tickets warning too; before, only the way out was checked (MIK-12077).
- A flight search that only Google can serve now says why Google was not asked when another search ran a moment before. It used to say only that every source was skipped (MIK-12078).

### Removed

- The environment variable TRVL_CROSSSHOP_ENRICH. Since 1.34.0, setting it only added a line saying that the separate price check for each leg did not run. Flight results keep the same fields (MIK-11547).

## [1.42.0] - 2026-12-31

### Changed

- Flight, hotel and ground searches look up the facts about the destination (weather, safety, holidays, currency) while they search, not afterwards. Three hotel searches with `--format json` ended 1.4 to 2.4 seconds sooner, with the same facts (MIK-11819).
- Safety advice comes from the US State Department, with its own wording, date and page. Its levels run from 1 to 4, and `level_max` in the JSON says so; the old source used 1 to 5. A place whose areas have different levels shows each area instead of one level (MIK-12070).

### Fixed

- Month-long stays in Berlin show the offers of HousingAnywhere. trvl asked for the 20 cheapest listings, and those had no price, so none were left. Listings under 150 euros a month are left out too: some landlords enter 1 or 100 euros for a whole apartment.
- Anyplace no longer counts as a hotel source. Its site stopped giving trvl its listings in June, yet every monthly search said it was checked. `--provider anyplace` still works and now says that the source cannot be read.
- Destinations show their country, safety advice and exchange rate again. Two free services had stopped answering, and trvl showed empty fields and a safety level of 0 without a word. Country facts now ship inside trvl, and a fact that could not be loaded is named in `missing` and in the text; a place without published advice says so (MIK-12070).
- Trivago's hotels have their prices and booking links back. Trivago had moved both into a list of sellers, so its hotels were shown without a price. trvl now takes the cheapest seller. A search also skips one request to Trivago that is only needed when Trivago renames its search (MIK-12069).
- `trvl import-inbox` names the PDFs, wallet passes, calendar files and Outlook files in a folder that it cannot read. It used to pass over them without a word, so a missing booking looked like a finished import. With no booking to import, `--save` says so and no longer saves an empty trip (MIK-11747).

## [1.41.0] - 2026-12-30

### Added

- `trvl import-inbox` reads ordinary booking mails, not only plain-text ones from KLM, Booking.com and Airbnb. It takes flights, trains, buses, ferries and hotel stays from any supplier that attaches the booking details mail programs use (schema.org reservations), with the total price when the mail states one. Files without a booking, and bookings that are cancelled or on hold, are listed by name. Everything stays on your computer (MIK-11747).
- With a price limit per night, each hotel's rooms that fit it come first and are marked `within`. Dearer rooms stay in the list, marked `over`, and a room whose full price is not known is marked `not_compared`. When no room is sure to fit, the answer says so.

### Fixed

- Baggage rules match the airlines' own pages, read on 2026-12-29 for 21 of 24 airlines. trvl said a cabin bag or a checked bag came with the cheapest fare on airlines where both cost extra, such as Lufthansa, KLM and Finnair, and gave a cabin bag to easyJet passengers who pay for one. Fees that no airline page confirmed are gone. `trvl baggage` now shows the size of the free small bag, and says which airlines could not be checked (MIK-12040).
- The total with a checked bag adds a typical fee, marked as an estimate, when the cheapest fare has no checked bag and trvl does not know the fee. It used to say "bags included" (MIK-12040).
- `checked_bags_included` is no longer filled in from Google, and `carry_on_included` is right. trvl took the cabin bag Google states for a fare for a checked one, and Google does not say reliably how many checked bags a fare has. `require_checked_bag` and the total with bags now go by the airline's own rules where the fare states nothing. The filter keeps a trip only when every airline on it is known to include a checked bag (MIK-12041).
- `trvl optimize` picks the cheapest flight with the bags you need counted, and says when a bag fee is an estimate (MIK-12041).
- The same hotel room found on two sites is shown once with both prices, also when the sites name it differently, such as "Deluxe King Room" and "King Deluxe". Two different rooms that share a name stay apart. `exact_room_match` changes with it: two sellers' rooms from different sites are only joined under it when bed, size and the rest agree, not on the name alone. A joined room shows the cheaper offer first, unless only the dearer one's price is confirmed, with that seller's link and terms (MIK-11659).
- One hotel sold by several sellers is no longer listed once per seller because one writes "10 Quay St" and the other "10 Quay Street, Oldport"; you see it once, with every seller's price (MIK-11658).
- Two hotels of one chain in the same building, such as a Courtyard and a Residence Inn, are no longer shown as one (MIK-11658).
- A room with a cheap rate that breaks a wish, such as free cancellation or breakfast, and a dearer one that meets it is offered at the dearer rate instead of being reported as not matching. Prices are compared in one currency and for the whole stay (MIK-12054).
- Prices found through SerpAPI: a hotel or room with only a price per night is now priced for the whole stay, so it no longer looks like the cheapest one, and the tax amount belongs to the total that is shown (MIK-12061).
- Two rates for one room found through SerpAPI, such as with and without breakfast, stay apart, each with its own price and terms.
- When a detailed hotel answer is too long and must be cut, the room and rate that fit your wishes best are kept.

## [1.40.0] - 2026-12-29

### Added

- `trvl ground` names the quickest trip below the table when the list does not start with it, and marks an arrival on the next day with +1 (MIK-12039).

### Changed

- The first home you save also sets the currency: New York gives dollars, London pounds. A command with `--currency` uses the saved currency when you type none; `trvl ground`, `trvl cars` and others gave euros. A currency you have chosen stays, and `trvl prices` compares `--current-price` in the currency of the held booking (MIK-12050).

### Fixed

- A train with a price is no longer listed a second time without one, such as the 07:36 from Berlin to Munich (MIK-12051).
- Without a Skyscanner partner key, which travellers cannot get, `trvl cars` ends with a link to compare the prices for that airport and those dates. It used to stop at "SKYSCANNER_API_KEY is not configured". `trvl prefs show` works, too (MIK-12048).
- `home` works wherever a command asks for a city, such as `trvl weather home` or `trvl ground home Prague 2027-05-01`: it stands for your saved home. trvl used to look up a place called "home" and showed its weather without a warning (MIK-12046).
- When the first command of a day is a quick one, such as `trvl --help`, or has no connection, the next command sends the anonymous daily count. trvl used to skip that day (MIK-12044).
- `trvl prefs set home Helsinki` works, by city or airport code, and `home` works as the origin of every command that takes one airport. A city used to be saved as typed, and later searches then asked for an airport called "HELSINKI"; a name that is no airport is now refused, also from AI assistants (MIK-12043).
- `trvl setup` no longer saves Helsinki as the home airport of everyone who presses Enter (MIK-12043).
- Trains and buses found through Transitous show who runs them, such as Renfe or iryo, so you know where to buy the ticket. trvl read the name from the wrong field and showed "transitous" (MIK-12039).
- Train and bus times from Transitous and from the Finnish railways (VR) are the local time at each stop. trvl showed them in UTC: an hour early in most of Europe in winter, two in Finland and in summer, and five or more off in America and Asia (MIK-12038).
- `trvl airport-transfer` starts at the airport's own station. From Rome Fiumicino it offered only a taxi, although a train takes 32 minutes, and from Copenhagen it missed the 15-minute train. When it finds no timetable at all, it says there may still be a train or bus (MIK-12038).
- `trvl airport-transfer --arrival-after` looks for trains and buses from that time on, also past midnight. It used to look at the morning and then drop what it found (MIK-12038).
- A search for trains and buses starts in the morning of the place you leave from, or now if that is later today (MIK-12038).

## [1.39.0] - 2026-12-29

### Added

- `trvl baggage finnair` and `trvl baggage "British Airways"` work: the rules came by airline code only, also for AI assistants (MIK-12035).
- `trvl flights` takes city names: `trvl flights Sacramento "New York" 2027-05-01`. It used to take airport codes only (MIK-12030).
- The commands that search from or to one airport take city names too, such as `trvl weekend Helsinki` and `trvl dates HEL Sacramento`. For a city with several airports, such as London, they list the airports to choose from (MIK-12030).
- trvl knows all 4,011 airports with scheduled flights instead of 212, so every city with an airport works by name, also for AI assistants, `trvl airports` and `trvl airport-transfer`. A name that fits several places, such as Springfield, is refused with the airports to choose from (MIK-12030).
- `trvl nearby Rome` and `trvl restaurants Rome` work: both took coordinates only. `trvl visa FI JP` and `trvl visa Finland "South Korea"` work without `--passport` and `--destination`, and country names work for AI assistants too. An unknown country now ends `trvl visa` with an error status (MIK-12033).

### Changed

- The examples in the help texts can be copied as they are: their dates move along, so none has passed. They were fixed dates in 2026, and trvl refused most of them (MIK-12035).
- A command written wrong says how to write it, with an example. It used to say "accepts between 2 and 3 arg(s), received 0". A word that is no subcommand, such as `trvl trips ad`, is refused with the nearest names; it used to be ignored. A departure date in the past is refused before any search (MIK-12035).
- `trvl deals` lists priced offers only, with routes between real places. It took articles such as credit card advice for deals, and read routes such as "How -> keep" from their headlines. Offers of Holiday Pirates now show their price, and a discount such as "save £100" is never taken for the price. When no feed answers, the command fails instead of saying that there are no deals. Secret Flying has no feed any more and The Points Guy's holds news, so both are gone (MIK-12034).
- `trvl restaurants` works again, with OpenStreetMap: the nearest places with cuisine and opening hours, and queries such as `--query sushi` or `--query vegan`. It said "No places found." everywhere. There are no ratings any more, and MCP's `search_restaurants` returns `cuisine`, `opening_hours`, `website` and `type` in place of `rating`, `category`, `price_level` and `address` (MIK-12034).
- One message over 1 MB no longer ends the MCP server. It gets an error, and the server goes on with the next message. Found and traced by @mustafasabahy, with a test case from @alex09x (#1133).
- `trvl nearby` lists the nearest places. It used to pick 20 by age of the map entry and sort those. When the map service fails, it says so (MIK-12034).
- `trvl ground Paris London`, and other trips with both ordinary and Snap Eurostar fares, no longer wait 20 seconds between trvl's two questions to Eurostar. trvl also stops asking for a Eurostar timetable that Eurostar no longer answers (MIK-12036).
- `trvl sun` shows the city's own time, such as `06:50` for sunrise in Tokyo, and names the day and time zone. It used to show UTC, and could take the sunrise from the next day. In JSON the times carry the city's offset, with new `date` and `time_zone` fields (MIK-12037).
- `trvl sun` and `trvl air` end with an error status when the lookup fails (MIK-12037).
- `trvl lounges` and `search_lounges` read the lounges from Priority Pass's own page for the airport, with terminal, opening hours, the page's address and when it was read. They used to answer from a list inside trvl that covered 30 airports and named lounges and cards nobody had checked. Airline and card-company lounges are no longer listed, because trvl has no source for them. When the page cannot be read, trvl says so and links to it (MIK-12031).
- `trvl find` skips connections without a lounge only when your saved lounge cards include Priority Pass. It used to do so for everyone, and dropped every connection outside a list of 20 airports. `--lounge-required` still turns it on (MIK-12031).
- The lounge filter drops a flight only when Priority Pass lists no lounge at a stopover. An airport that could not be checked keeps its flights, and the answer names it (MIK-12031).
- Searches answer sooner. A flight search asks Google Flights, Kiwi, Skiplagged and the airlines at the same time, and a round trip asks for its fares and both of its legs at the same time. A hotel search asks its other sources while Google's pages load. Before, each waited for the one before it (MIK-11819).
- The cheaper-day tip asks Kiwi once for the three days either side of yours, while the flight search runs, with your filters. It used to run six full searches afterwards and often ran out of time (MIK-11819).
- The search for a cheaper alternative takes what is left of about 8 seconds, and at least 1, instead of up to 12 seconds on top of the flight search. `trvl hacks` still checks everything (MIK-11819).
- Kiwi and the airlines are asked for prices in the currency you see, not in the one Google answered in (MIK-11819).
- A flight search from one airport to another waits at most 5 seconds for Skiplagged once other sources have a price. In the terminal, a cheaper Skiplagged fare is added below the table when it arrives. An assistant is told to ask again with `provider=skiplagged`, which gets the fares of the same request. `--format json`, `--provider` and `--provider-timeout` wait as before, and so does a search with no other fare (MIK-11819).
- trvl sends Skiplagged one request per search instead of two, none for the quick savings check, and none before the time a refusal names (MIK-11819).
- Booking.com answers the first hotel search on a machine in about 3 seconds instead of 11 (five cities tried). trvl opened a browser for a fixed 8 seconds to get past Booking.com's check, so the hotels usually came too late and were left out. The browser now closes as soon as the check is passed (MIK-11819).
- A hotel search waits at most 8 seconds for the sources besides Google, instead of 10. `--provider-timeout` still sets another time (MIK-11819).

### Fixed

- Free text reads places the way people write them: "New York to London tomorrow", "Helsinki to Tromsø" and "plan a trip to Ho Chi Minh City" now work. A name that fits several cities is left open; "HEL to San Jose" used to search San Diego (MIK-12030).
- Without a starting point, trvl takes an airport near you. In a city it did not know it took the country's main airport, so someone on Tenerife got Madrid (MIK-12030).
- `trvl prices rebook` compares what both stays cost in full, for the guests you saved. It used to compare the price of your booking with a price per night, so a stay of several nights could look like a large saving. A price in another currency is refused instead of saved (MIK-11820).
- `trvl prices rebook` no longer tells you to re-book when a price is lower. trvl does not know which room you booked, so it says the price is lower and what to compare first. In JSON the action is `check_lower_price` instead of `rebook_lower_price`, and `trvl arbitrage-report` gives such a finding low confidence (MIK-11820).
- When Kiwi or Skiplagged refuses a request, trvl stops asking that source for as long as it says, or for a minute when it names no time. The next `trvl` command keeps to that too. Before, the next search, or the search for cheaper days, could ask again at once (MIK-11819).
- Kiwi and Skiplagged requests follow a redirect only within the same site and over HTTPS (MIK-11819).
- Places are looked up by their English names. `trvl hotels Athens` searched Athens in Georgia, USA, and found nothing; Rhodes was taken for a village in France, Heraklion for a place in Egypt and Alexandria for a town in Italy. Local spellings such as Wien still work (MIK-11819).

## [1.38.0] - 2026-12-28

### Added

- `trvl flights` takes `--depart`, `--arrive`, `--return-depart` and `--return-arrive` (such as `09:00-12:00`, `09:00-` or `-18:00`) and `--max-duration`. The MCP tool `search_flights` takes `depart`, `arrive`, `return_depart` and `return_arrive`; `depart_after` and `depart_before` still work (MIK-11969).
- `trvl flights` takes `--alliance` and `--layover-at` (MIK-11968).
- In a terminal, `trvl dates` says how far it is while it runs (MIK-11971).

### Changed

- A departure window no longer limits the return flight. Give the return flight its own window (MIK-11969).
- Kiwi and Skiplagged are asked with the times, airline, stops and duration you want. Kiwi sends 15 trips at most, and trvl used to filter those afterwards. Naming an airline used to leave both sources out (MIK-11969).
- `max_duration` limits each direction of a round trip on its own, not the sum of both (MIK-11969).
- A search at one named source (`--provider`) keeps to the stops, duration, airline and times you ask for, also when that source ignores them (MIK-11969).
- Google Flights itself is asked for the airline, alliance and connecting airport you want, so fitting flights beyond its usual first rows are found (MIK-11968).

### Fixed

- When one flight source sends an answer that crashes trvl's reader for it, that source is reported as failed and the others still answer. Before, trvl stopped.
- `trvl dates --round-trip` reads a whole month of return trips from Skiplagged's price calendar, and asks Kiwi once per week of departures, instead of searching every day. The slow case took more than eight minutes and left out four pairs of days in ten. The three cheapest calendar prices are searched again, prices that were not are marked "approximate" (`approximate` in JSON), and dates that neither source priced are searched one by one as before (MIK-11971).
- A Skiplagged return fare made of separate bookings says "separate tickets". trvl showed it as one round-trip fare, and did not mark changes between airlines as at your own risk (MIK-11971).
- trvl says when a source is missing because it needs a browser. Booking.com and Trainline answer only through Chrome, Chromium, Brave or Edge, which a server or container often does not have. They then dropped out with an error code, or in `trvl ground` with nothing at all. The answer now says what to install, and for Trainline that `--allow-browser-fallbacks` switches that way of asking on (MIK-11605).
- `trvl hotels` names every source that failed, timed out or refused under the table. It named only some of them, so prices could look complete when Booking.com was missing (MIK-11605).
- "Take the overnight bus" is suggested only for a trip of one night. trvl could not read the arrival time FlixBus sends, so a 33-hour trip from Helsinki to Prague over two nights counted as an overnight bus (MIK-11660).
- `trvl optimize` with flexible dates adds the airline's bag fee to every day, not only to your own date, so another day no longer looks cheaper by the bag fee. When the airline's bag rules are not known, the option says that the bag fee is not included, and it ranks as if it had the highest fee trvl knows (MIK-11944).
- A return search shows a nonstop flight whenever a source returned one. trvl kept only the cheapest fares, so a dearer nonstop was often cut and the list held only long trips with changes. The nonstop now keeps a place in the list, with no extra search (MIK-11661).
- `trvl optimize` searches the trip you asked for first, no longer after the flexible dates. When it has no price, the answer says so and why, before the other options (MIK-11661).
- `trvl multi-city` prices each flight on the day it leaves. Every flight but the one home was priced on the departure date, so the total was for a trip nobody could take. `--nights 4,3,5` (MCP `nights`) gives the nights in each city; without it they are spread evenly between the two dates, and the answer says so. With four or more cities the three most promising orders are priced on their real days (MIK-11661).
- A flight search that runs out of time shows what the quick sources found and names the ones that did not finish. In a long command, such as `trvl optimize` or `trvl multi-city`, a late search lost everything it had found. `route`, `trip`, `trip-cost`, `weekend`, `multi-city`, `when` and `nested` now stop after 60 seconds, as they do for AI assistants; they had 90 or 120 seconds in a terminal (MIK-11661).
- `trvl train` shows trains only and `trvl bus` shows buses only. Both were other names for `trvl ground` and listed every kind of transport. `--type` still decides when you give it (MIK-11960).
- The help of `trvl mcp install` no longer names a `--client --list` form that ended in an error; the help itself lists every client (MIK-11960).

## [1.37.0] - 2026-12-26

### Changed

- One-way date views (`trvl dates` and the cheapest-day searches built on it) need fewer Kiwi searches: trvl asks for a week of days at once, and asks a day on its own only when the week left it out.
- Two flight searches in quick succession are less likely to end in a 15-minute Google pause: trvl leaves at least 25 seconds between Google Flights pages from one machine. The second search waits its turn, up to 25 seconds, and says so in the terminal. A search without the time to wait shows the other sources' fares and says when Google can be asked (`retry_after`) (MIK-11547).

### Fixed

- Kiwi's fares are back in most searches. trvl did not say who was asking, and Kiwi failed most of those searches with "Something went wrong"; trvl now gives its name.
- A flight search for two or more adults shows the total for all of them. Ryanair, Wizz Air and Transavia fares were for one traveller and ranked as cheapest against totals; bag fees now count once per traveller, and price history is kept per party size. easyJet, Vueling, Norwegian and Air France-KLM do not say whom their price covers, so they are skipped for two or more adults, with the reason. The trip plan no longer multiplies a total by the number of guests again. Watch alerts say their flight price is for one adult (MIK-11941).
- With two or more adults, savings are measured against the fare shown, not a multiple of it, and nearby-day prices recorded for one adult are left out. Error-fare and flash-sale tips judge the fare per traveller, and name only the fare found: the "typical" price and the percentage below it came from a fixed table and are gone. The bag fee text shows the amount for everyone, and Ryanair, Wizz Air and Transavia booking links open with the number of adults you searched for (MIK-11941).
- For two or more travellers, `trvl optimize` counts the bus, train or ferry to another airport, and the train fare, once for each traveller. It counted one ticket for the whole group. It offers the overnight ferry only to one traveller, because its price does not say whether it is per person or per cabin (MIK-11941).
- `trvl optimize` converts train, ferry, airport-transfer and bag costs from euros into the currency of the result. It showed a €40 train as SEK 40 and ranked it as that. Without an exchange rate it leaves out an option that needs a train, ferry or transfer cost; a flight stays, and its line says the bag fee is not included. Error-fare and flash-sale labels compare the fare in euros, and savings are measured against the direct booking also when it carries such a label (MIK-11941).
- `trvl flights --deep` looks for savings with the cabin, stops and airlines you searched for. It compared a business-class fare with economy fares. It also takes the fare it measures against and that fare's currency from the same flight (MIK-11941).
- `trvl optimize` suggests a hidden-city ticket only when its flight really stops at your city, and prices that flight. It no longer suggests one for a return trip or with a checked bag, so fewer savings show.
- A flight search takes the fare it measures a saving against and that fare's currency from the same flight.
- A saving is now always your fare minus the live price of the other trip, for the same travellers, and the headline names the cheapest one. Tips used to estimate their own saving, some against a fare you were never shown. A tip whose other trip has no live price is still listed, without a saving, so you will see fewer savings than before. The JSON of `trvl hacks` has the other trip's price in the new field `price` (MIK-11660).
- `trvl multi-city`, `trip`, `trip-cost` and `optimize` ask Kiwi, Skiplagged, Ryanair and Wizz Air again. Since 1.34.0 they asked only Google, one page per command, so most flights of a trip had no price and multi-city mostly answered "no complete route" (MIK-11940).
- Kiwi searches use the argument names Kiwi expects now. It had renamed the ones for travellers, currency and flexible dates, and it ignores names it does not know (MIK-11940).
- Multi-city says "not every source answered" for a flight without a price when a source refused or failed, instead of "no fare found" (MIK-11940).
- When multi-city finds no complete route in a terminal, its extra Google Flights pages go to the flights that are missing, up to four, and the route appears once they have a price (MIK-11940).
- A Kiwi search that failed on Kiwi's side is no longer shown as "no flights". Kiwi reports such a failure inside a normal reply, which trvl did not read; on busy routes that hid Kiwi's fares in up to two searches of three. trvl now asks again, up to twice, and otherwise names Kiwi as failed (MIK-11544).

### Added

- `trvl flights --compare-cabins` in a terminal shows its answer, then asks Google Flights for the other three cabins, 25 seconds apart, and shows the updated prices; Ctrl-C stops and keeps the fares found so far. JSON and pipes get the first answer only (MIK-11547).
- `trvl multi-city` in a terminal shows its answer, then asks Google Flights for up to four more flights of the route, 25 seconds apart, and shows the updated prices; Ctrl-C stops and keeps the fares found so far. The table names whose fare each price is (`source`), and JSON and MCP list the flights without a Google answer (`google_not_asked`) (MIK-11547).
- The ITA Matrix link (`matrix_url`) now also comes with one-way trips, more than one adult, business class, airport lists and non-stop searches. First class, premium economy, one stop and every other filter still leave it out (MIK-11550).

## [1.36.0] - 2026-12-25

### Added

- trvl keeps the Google Flights fares of a search for 3 hours, so repeating it, or repeating it with another price, duration, airline or departure-time filter, shows them again without asking Google. A line says how old they are (`retrieved_at` in JSON and MCP), and it works while trvl waits after a Google refusal. Date views and the savings pass do not use the kept fares (MIK-11488).
- A ground search that returns a Tallink fare also names Tallink's current discount codes for the route, in Tallink's own wording, with the last travel date and a link. trvl reads Tallink's offers page at most once a day, never applies a code to a listed fare, and shows nothing when the page cannot be read. JSON and MCP carry the codes as `offers` (MIK-11571).

### Fixed

- A ferry search lists each sailing once: the same boat from the line's own site and from a booking site is one row at the cheapest fare, with every price in `sources`. Two companies leaving at the same minute stay two rows, where one could swallow the other before. Ferryhopper's times no longer carry a "Z" that made local times read as UTC (MIK-11598).
- When a live source gives a ferry line's sailings for a route and day, trvl no longer adds departures from its own built-in timetable, which could name boats that do not sail that day. Without a live source they are shown as before, marked as estimated (MIK-11598).
- When Google sends its Flights front page instead of results, as it does to some networks (GitHub's servers, for one), trvl says so and links the search, instead of suspecting a changed page layout (MIK-11488).
- `--no-cache` now applies to flight searches; before, it did nothing there (MIK-11488).
- A flight search in the terminal is no longer followed by a second Google request that could only fail: the deals shown below it come from the deal feeds alone. `trvl deals` still asks Google (MIK-11488).

## [1.35.0] - 2026-12-25

### Added

- When a flight search gets no Google Flights fares, the Google row says when Google can be asked again and links the exact Google Flights page to open in your browser; JSON and MCP carry the time as `retry_after`, and a wait Google names is now honoured up to 7 days (MIK-11488).
- A round trip on fixed dates in economy for one adult between two airports now carries `matrix_url`, the same search on ITA Matrix for your own browser; trvl sends nothing to Matrix, and any other setting leaves the link out (MIK-11550).
- The room and price tools take the party: `hotel_rooms`, `hotel_prices`, `trvl rooms` and `trvl prices` accept `guests`, `children_ages` and `rooms` (`--guests`, `--children-ages`, `--rooms`) and name the party they priced; several rooms get a note that prices are for one room. `trvl hotels` takes `--children-ages` and `--rooms`, and `--children` stays but is hidden from help. A party with children is not sent to the optional Google room-detail relay (MIK-11564).

### Fixed

- A hotel search for a family no longer asks for too many people: `guests` is the whole party, but Google Hotels, Agoda and Trivago counted the children twice and Booking.com as adults. Booking.com now gets the children's ages and Trivago the room count (MIK-11564).
- `hotel_prices` takes an optional `location`, so its search-page fallback runs as in `trvl prices`, and it refuses a hotel id that is not a Google id; the hotel prompt and the next-step suggestions point only at rows with a Google id (MIK-11564).
- `search_hotels` no longer shows two of a hundred hotels when one row has a very long room list: room lists are shortened first, the row says how many rooms it left out in `rooms_omitted`, and `hotel_rooms` still lists them all (MIK-11569).
- A failed `trvl flights --format json` (or `--compare-cabins`) prints one JSON object, not the result and then a second error object (MIK-11568).

## [1.34.0] - 2026-12-24

### Added

- Ground search can ask Baolau for trains, buses and ferries in Japan, China, Vietnam, Thailand, Laos, Malaysia, Cambodia and Myanmar, for now only when a search names it (`--provider baolau`, or `provider` in the MCP tool) and only for a pair inside one country or across a land border it sells. Its prices are from its last check of the operator, so they show as estimates with the check date; a check older than 30 days, or a departure with nothing on sale, shows as a schedule only. Flights in its answers are left out. A day with nothing on file gives the Baolau page link in the provider row, and results with Baolau rows carry the credit "Train, bus and ferry data: Baolau" (MIK-11555).

- Place lookups for weather, bike-share, hotels, ground routes and destination info now share one lookup: a place found once is remembered for the run, and lookups for the same place at the same time share one request. The public Nominatim server's limit of one request per second holds for the whole program. A `trvl route` over six places makes 6 lookups where it could make up to 18 (counted in a test, not measured live; a failed lookup is asked again). `TRVL_NOMINATIM_URL` points trvl at another Nominatim server. These lookups now follow trvl's proxy rules, so a proxy on a private address needs `TRVL_ALLOW_PRIVATE_PROXY=1` and a proxy with a user name is not supported. A failed place lookup no longer counts against the Transitous circuit breaker, and a destination section that could not be fetched now says so in `destination.note` instead of disappearing.

- The downloads now include the licence texts of the code they contain. Every release archive, the Docker image and the npm package carry `LICENSE` and a new `THIRD-PARTY-LICENSES` with the licence and notice texts of the Go modules compiled into trvl (and of fli, whose Google Flights encoding trvl follows). A CI check fails when `go.mod` changes without regenerating it, and a release does not publish from a commit where it is stale; regenerate it with `go run ./scripts/licenses` (MIK-11555).
- Round-trip date results say what kind of fare each price is. `trvl dates` shows a Fare column ("round trip", "round trip, from" when the return flight is chosen at booking, or "two tickets"), and prints that booking warning once below the table. JSON and the MCP dates tool carry `fare_type` (`round_trip` or `split_tickets`) and the `warning`. Which searches run is unchanged (MIK-11544).

- FlixBus stops carry station coordinates when FlixBus's stations lookup lists them; a failed lookup leaves the stop with its id only.
- `go run ./cmd/trvl-readout` prints the weekly readout of the usage counters for the operator: the useful-result rate over `search_` capabilities, the capability mix and the installs active on two or more days, over seven UTC days. It reads the Analytics Engine dataset with a Cloudflare read token (`CLOUDFLARE_API_TOKEN`) or the reference receiver's file (`-ndjson`), removes resent reports as `workers/heartbeat/README.md` describes, refuses a window in which a day has no report, sampled input or a window older than the retention, and prints counts only (MIK-10352).
- trvl serves its skill over the MCP Skills extension (protocol 2026-07-28 only: `skills/list`, `skills/get` and `skill://trvl/SKILL.md`), and `trvl mcp install --client claude-code` also installs it as `~/.claude/skills/trvl/SKILL.md`. An existing config entry and a differing skill file are left alone without `--force`; `--force` replaces both. Claude Code loads served skills in interactive sessions only, not in headless runs or sessions with a custom `ANTHROPIC_BASE_URL`; the installed copy covers those.
- The first time trvl reads your browser's cookies for a site, it prints one line on stderr (directly, so no log level hides it) naming the site and `TRVL_NO_BROWSER_COOKIES`, the switch that stops the reads. It says so once per site, recorded in `~/.trvl/browser_cookie_notices.json` (once per site for each run if that record cannot be used); reading stays on by default, and results and JSON output are unchanged. The earlier nab-path notice, once per run, is folded into it.

### Changed

- A flight search asks Google Flights for one results page per user action (one CLI command or MCP tool call), and only for the route and dates the user asked for. Searches trvl runs for its own reasons ask Google nothing: savings alternatives (nearby airports, other dates, hidden city and the rest), round-trip legs, date sweeps and prefetch. The same page asked twice at once is sent once. Airports typed as a list (`trvl flights AMS,RTM BCN,GRO`, the MCP flight search) share one Google page that names all of them, up to 5 per side: each fare stays with its own airports, a pair Google listed no fare for says "no fare among the rows Google returned for this list", a round-trip fare from such a page says it is the round-trip price for the whole list (the flight home may use another airport of the list), and a fare whose currency the page does not confirm is shown without a price. A city code in a list (LON, NYC, ...) and a sixth airport are searched by the other sources only, and their Google status says why; a side typed as city codes only (`LON,PAR BCN`) is searched as before, the first pair getting Google. One airport per side is unchanged. Trip search's own nearby and home airports still give Google to the first pair; the others say "not asked: one Google page per search". Before, one one-way search sent up to 8 pages and met Google's bot check. Searches that do not carry the allowance say "not asked: this kind of search does not ask Google yet" in their Google status (MIK-11488).
- Commands that run several flight searches give their one Google page to the search the user named, and the other searches say "not asked: one Google page per search":
  - `trvl flights --compare-cabins`: economy.
  - `trvl find` and the MCP find tools: the user's own route, with the user's own airport searched before the nearby ones. A hidden-city probe asks no page; a `trvl find` date sweep asks none on any day.
  - The MCP `trvl://watch/ORIGIN-DEST-DATE` resource: its route.
  - `trvl trip`: the round-trip fare search, or the outbound of a one-way plan. The plan's flight coverage includes the round-trip search, so it reports Google's answer, not the "not asked" of the legs.
  - `trvl trip-cost`: the outbound.
  - `trvl multi-city`: home to the first city named.
  - `trvl optimize`: the direct booking.
  - `trvl hacks`: its baseline search; the detectors ask none (MIK-11488).
- Public holidays now come from version 4 of the holiday service, because version 3 ends on 31 January 2027. trvl versions before this one stop showing public holidays then.
- Watch alerts pass their text to the desktop notifier as data on macOS, Linux and Windows: as program arguments, and as environment entries for PowerShell, never as part of a script. The text is cut to 255 UTF-16 units (the unit Windows counts a balloon in), a control character or a direction-override or isolate character (U+202A to U+202E, U+2066 to U+2069) shows as a space, and a hotel name or keyword list is cut to 60 units so the price stays in the message. On Linux, `<`, `>` and `&` in the message show as look-alike characters (`‹`, `›`, `+`), because a notification body is markup on most desktops and plain text on others and no single escape suits both (MIK-11546; thanks @lawswit for the report).
- Google Flights search can return fares again, but not every time: Google sometimes answers with a bot check instead. Google's shopping API has served only its own page script since around August 2026, so trvl now reads the public results page. A one-way search costs one request and a round trip one (Google's own round-trip page; its one-way legs come from the other sources, since a second Google page seconds later meets Google's bot check), and nothing is retried. When Google round-trip rows are left out of the table, the output says how many and why. A bot check, a consent page or an error inside the page reads as `blocked` and pauses Google Flights; a refused calendar, grid or explore call pauses just those calls, never flight search. The Google status lists what the page cannot filter: less emissions, bags and exclude basic economy are not applied; price, duration, airline, alliance and departure-time limits are applied by trvl to Google's rows only. A date range priced day by day (`trvl dates`, MCP `search_dates`, the trip optimizer) skips Google and says so, and a range where nothing priced and a search failed reports the failure instead of "no prices" (MIK-11488; #1015, thanks @gerardo).
- Searches that run many flight searches for one answer ask Google Flights no page, and the answer says so: `trvl when` and the MCP trip-window tool, `trvl route` and the MCP route tool (a new `notes` field), and a multimodal plan with a flight leg. A search whose savings pass ran says, under "Not covered by this search", that Google Flights was not asked for the alternatives. The `examples/basic_search` program asks Google its one page again. A coalesced trip plan gives its one page to the user's own round trip. Book-direct re-pricing (an opt-in experiment behind TRVL_CROSSSHOP_ENRICH) is switched off; it priced every segment on Google, and its status now says it did not run instead of reporting a failure (MIK-11488).
- `trvl dates`, the MCP dates tool, the trip optimizer and smart dates price each date one by one and no longer call Google's calendar endpoint, which Google refuses for automated clients. `--legacy` is hidden and does the same as the default. A range that was not fully searched says so in a `partial` field (and in the CLI and MCP text), naming the days not searched, the days searched in part and the failing provider. A provider that refuses during the range is not asked for the remaining dates and is named once. Smart dates and the trip optimizer compare a range's prices in one currency: a day priced in another currency is converted, or left out and named when no rate is known. A refused `trvl grid` or `trvl explore` says trvl cannot currently retrieve that Google data, with the reason (the grid also points to `trvl dates --round-trip`), and explore no longer loads the Google Flights page before each explore request, nor asks Google again after an empty answer. A refusal whose answer is cut off after its status row still pauses the Google calls (MIK-11523).
- A round trip searched across the default sources (not one named `--provider`) ranks every fare in one currency: `--currency` (MCP `currency`), else your display currency preference, else EUR. Fares in another currency are converted first, with their all-in price; a fare with no exchange rate or no currency is never paired, summed or ranked, and up to 10 of them (5 per currency) are listed apart in `unranked_fares`. A round trip whose only fares are unranked is answered, not failed. The round-trip status counts, for every source, the rows the result leaves out, each row once, and why: the plausibility rule that removed them, the 12-row cap, the unranked list's limit, no exchange rate, or no pair shown (MIK-11488).
- A round-trip fare's `stops` counts both directions for Kiwi, AF-KLM and Google, as Skiplagged and composed pairs already did. Before, a Kiwi or AF-KLM fare with a nonstop outbound and a one-stop return read as nonstop and was then dropped as implausible, and a nonstop-both-ways Google fare carrying its return read as one stop. A nonstop filter on a round trip now means nonstop both ways for every source (MIK-11488).
- A one-way flight search ranks every fare in one currency: `--currency` (MCP `currency`), else your display currency preference (EUR by default), so the outbound and the return of one trip rank in the same currency; it was whichever currency Google answered in. A fare already in that currency is returned as it was. A fare with no exchange rate to it is listed apart, never ranked or held to the price limit, and the reply says why (`currency_note`). A round trip now ranks in the same currency too, not in the currency of Google's round-trip page. `--max-price` and the MCP `max_price` are in that currency and are applied to the converted fare; before, a provider read the number in its own currency, so a 90 USD fare passed a 105 EUR budget at about 108 EUR. A single named provider's fares are converted too (they stayed in the provider's currency), the CLI no longer converts at print time, and a converted fare keeps `original_price` and `original_currency` and reads `~EUR 108 (USD 90)` in the table. A fare with no currency or no exchange rate is not ranked: it is listed apart under the table and in `unranked_fares`, and a reply with only such fares is answered, not failed. A price limit that leaves nothing now says how many fares are above it and which is the cheapest (`budget_note`). A round trip's price limit now holds for the total of every pair and native fare (it bounded only each leg and Google's fares). The cheapest line, the MCP summary's cheapest and nonstop picks and its hack input take only fares with a price. The carry-on and baggage fees (stated in euro) are converted to the fare's currency before they are added; a fare whose fee has no exchange rate is listed apart in the default search and shows `n/a` as its all-in cost in `trvl flights` and no all-in cost in the MCP reply. The book-direct alternatives are converted, held to the limit and sorted in with the rest, and a cross-shop segment is priced only in the currency asked for. The saved flight budget is converted to the fares' currency, and with no rate it filters nothing and the reply says so. A round trip holds its pairs to the limit before the cap of 12 (a result sorted by duration no longer loses an affordable pair to faster, dearer ones), searches its legs without the limit, pairs legs whose currency codes differ only in letter case, and counts the native fares its list apart holds back. The budget note counts the plausible, distinct fares; the baggage breakdown names its amounts in the fare's currency; the list of fares listed apart says how many it holds back (`unranked_omitted`); and a named provider's fares meet the same plausibility rules as the default search (MIK-11533).
- Fixed: the stops filter (`--stops`, MCP `max_stops`) was ignored for Kiwi, Skiplagged and AF-KLM round-trip fares; only Google's were filtered. Every native round-trip fare is now filtered per direction, as Google's own filter is: nonstop means nonstop both ways, one stop means at most one stop each way. A fare whose stops cannot be placed in a direction is kept only when all its stops would fit in one direction. Fares the filter removes are counted in the round-trip status (MIK-11488).
- `trvl find` names each bundle's price in the currency it is in (it wrote a euro sign or "EUR" on every price), and the MCP price watch keeps its last price per currency, so a check in another currency is a first check there and not a price move. The saved flight budget is converted under the search's own context. A multi-city route through a leg with no fare is left out instead of being priced at 9999; with no complete route there is no total, and the answer names the legs that lack a fare.
- `trvl multi-city` and MCP `optimize_multi_city` price the flight home on the return date (the second `--dates` value, MCP `return_date`); every leg was priced on the departure date, so a route could have a total with no fare on the day you fly home. Each leg now says the date it was priced for (a Date column, `date` in JSON, and in the MCP summary text). Every leg is searched in one currency (`--currency`, else your display currency preference, EUR by default; `--currency` converted only the table before, so table and JSON could differ) and a leg with no fare in it has no price, so a total never adds two currencies; a leg whose first fare had no price no longer loses the priced fares after it. A failed result carries no cost fields, and the home airport in the visit list, a date that is not one, or a return before the departure is refused before any search; the multi-city capability passes the return date to the CLI, and `return_date` is now required there (a capability caller that left it out must send it; the MCP tool keeps it optional). `trvl find` measures a saving against a direct fare in the bundle's own currency, and `trvl find --within` ranks every date in one currency and says how many bundles in another it left out (`unranked_fares` in JSON). The MCP price watch link is no longer seeded by a round-trip search, takes its price and currency from one fare that names its currency, and never keeps a zero fare as a price; watches saved by id keep their stored prices and history. The flight tips after `trvl flights` start from the cheapest fare with a price (MIK-11533).
- `trvl find --within` with `--return-nights` returns that many nights after each swept date (it kept the first date's return); with `--return`, a date that departs after it is named and not searched, and when every date does, find says no date was searched and why; a `--return` that is not a date is refused. In `trvl find`, a bundle with no price ranks after every priced one, reads "unpriced" (not €0) and claims no saving, and the fares listed apart (no currency or no exchange rate) are listed under both find tables and in JSON (`unranked_fares`, `unranked_omitted`), also when they are the only fares a partial search found. A multi-city leg with no price says why (search failed; not comparable: no exchange rate, or no currency; no fare found), a route found while some legs had none is called the best among priced routes (`unpriced_legs`), and a malformed `--currency` or a city listed twice is refused before any search. The MCP price watch link is seeded only by a search it repeats (no cabin, stops, bag or price filters; one traveller), says when fares were found but none is comparable, and every legacy watch link says it checks the one-way outbound fare (a round trip is not priced) (MIK-11533).
- The Google Flights note no longer gives a row count before filtering when a price limit met rows in another currency than the ranking one. A round trip's native Skiplagged status says how many one-way rows it left out (the round trip composes its legs instead). The MCP flight reply says that the listed-apart fares it does not list were also not checked against its layover, lounge, connection or airline filters. `trvl multi-city` refuses a blank `--currency`, and lists at most six unpriced legs plus a count of the rest on success too (MIK-11533).
- README: a short note for building from source in mainland China (a Go module proxy that may help, untested from there) and a line asking for issues in English.
- The skill's `allowed-tools` is one space-separated string instead of a YAML list.
- Google Flights answers with status 9 or 13 now have the reason `blocked` (before: `other` for 9, `rate_limited` for 13); scripts that read the reason see the change. Google turns away automated flight searches while it serves a person's browser, so the message says the request was blocked and no longer speaks of a quota or a rate limit. An HTTP 403 from Google Flights keeps `blocked` and loses the rate-limit sentence. A call trvl skips because an earlier Google refusal still holds now reads "google flights not asked" with the time it will ask again. HTTP 429 and Google's rate-limit error object still read `rate_limited`.
- A Google Flights refusal (status 9 or 13, or HTTP 403) now pauses only Google Flights: Google Hotels and the city lookup keep working. Before, a status 13 on a flights search paused every Google call on the machine for up to 15 minutes, and status 9 or 403 paused nothing, so the next flights search asked again at once. Now each of the three pauses Google Flights, on this machine and for other trvl processes on it, until Google's Retry-After or 15 minutes; the first flights search after that asks once. Google Flights stays in the default search; the other sources answer meanwhile. HTTP 429 and Google's rate-limit error object still pause every Google call. The price grid reads status 9 as blocked instead of a parse error, and status 13 as blocked instead of a rate limit.
- `trvl mcp install --client codex` now uses the Codex CLI when it is on PATH: it lets `codex mcp add` edit a temporary copy of `config.toml` (comments and other settings stay as they are, an existing trvl entry is replaced in place, so `--force` no longer leaves two trvl tables) and publishes the result only if Codex succeeded. The config location follows `CODEX_HOME`. A config Codex cannot load stops the install with Codex's own message and writes nothing. Without the Codex CLI, trvl writes the entry only into a missing or empty `config.toml`; any existing content is left alone and the entry to add by hand is printed.
- `trvl mcp install` publishes the client config and its `.trvl.bak` backup from staged owner-only files instead of writing in place: an existing file is replaced by rename, a new one is created by hard link (so a file that appeared in the meantime is never replaced), and a failed step leaves the old file intact. Before publishing it checks again that the config (and an existing backup) still resolve to the same file with the same mode, and the config has the same bytes, and aborts with a retry message if not. If the config cannot be published, the config is untouched, but the backup may already hold the pre-install config. Replacing an existing config by rename breaks hard-link aliases of it: the link keeps the old file. The backup is always mode 0600; an existing config keeps its mode, a new one is 0600. It refuses a backup that is the config itself or a destination that is not a regular file, stops when the config cannot be read, and follows a symlinked config to its real file. Group ownership and extended ACLs of a replaced config are not preserved.
- The browser is opened through one launcher command on every system, with the address as a single argument. Only `http` and `https` addresses with a host are opened; anything else returns an error and opens nothing (MIK-11546).
- Weather, air quality, nearby places, travel guides, converted prices, sun times and bike-share name their data source with a link. Every visa answer shows the date of its rules and says to check with the embassy. Airport transfer advice is marked as trvl's own and possibly out of date. JSON and MCP carry the same in `attribution`, `advice` and `guidance` (MIK-11558).

### Removed

- The unused macOS page-read helper is removed; it had no caller (MIK-11546).

### Fixed

- A date-range search (`trvl dates`, and every route into a per-day sweep) no longer says that easyJet, Vueling or Norwegian "refused" when they are only not set up; a source counts as refusing only after it was asked. A source that did refuse is named once, as "refused (reason) and was not asked again in this range", by its own name also in a round-trip range, where a refusal on either flight stops the source for both, without the day it was first seen on, which was not always the earliest. When the range was not fully searched, a source that answered with no flights on every day of it is named, for example "Kiwi returned no flights on any of the 9 days" (MIK-11544).
- Date, trip, find, cabin-compare and multi-city searches, and price watches, no longer send extra searches for cheaper alternatives whose results they never showed, so sources refuse less often. `trvl flights`, the MCP flight search and `trvl plan-all` (MCP trip coalesce), which show those alternatives, still look for them (MIK-11544).
- `--provider kiwi` and `--provider google` (MCP `provider`) are refused with the message a list containing them already gave, instead of silently running the default search with every source. Empty and `default` still mean the default search (MIK-11544).
- FlixBus prices now include FlixBus's service fee, so the price shown is what one online booking costs (MIK-11555).
- `trvl ground` and the MCP ground search now recognise a FlixBus city typed without its accents among the cities FlixBus suggests: `Queretaro` picks a suggested `Querétaro`, `Lodz` a suggested `Łódź`, `Tromso` `Tromsø` and `Αθηνα` `Αθήνα`, with or without a country (`Queretaro, MX`). Before, such a city was picked only when it was FlixBus's first suggestion, and with a country it was never picked. A city typed in its exact spelling still wins, so two cities that differ only by an accent stay apart. The same matching now serves bucket lists and Ferryhopper port names, so `Lodz` and `Tromso` match there too; a mark that makes another letter, as in Cyrillic `й` against `и`, is no longer ignored (MIK-11555).
- A browser-cookie read for a site under a multi-part public suffix (`booking.co.uk`, `example.com.au`) no longer takes the cookies of every other site under that suffix out of your browser's store. trvl cut the host to its last two labels (`co.uk`) for the store filter, so a read for `booking.co.uk` read every `.co.uk` cookie in the store before keeping the right site's; and a provider whose approved endpoint was on such a domain counted any other `.co.uk` address as the same site when deciding whether to send your cookies to its preflight URL. Both now use the registrable domain by the public-suffix list, the site the one-time cookie notice names, and a host that is itself a public suffix takes no cookies; an address is no longer cut to its last two octets. For ordinary hosts under `.com`, `.org` and the like the site is what it was; a site under a private suffix such as `blogspot.com` is now its own site, and a domain that only ends with another's text (`evilbooking.co.uk` for `booking.co.uk`) is no longer taken (MIK-11522).
- The one-time browser-cookie notice (MIK-9169) now treats `.booking.com`, `booking.com.` and `booking.com.:443` as the site `booking.com`, so two spellings of one host no longer print two notices; its wait for the record's file lock is 25 ms instead of 2 s (a contended lock falls back to once per process, so a notice can repeat in that rare case), and a symlink, FIFO or other non-regular file at `~/.trvl/browser_cookie_notices.json` is treated as an unreadable record (as is one larger than 64 KiB): not read through, not written over. A host with non-ASCII letters is one site with its punycode spelling in the notice and the browser-cookie filter, and a lookalike letter (the Kelvin sign for k) is not the ASCII site there nor in the provider consent check. The consent check still refuses a non-ASCII target host: write a provider's preflight address in punycode (MIK-11522).
- A flight price check (the watch daemon and the MCP `check_watches` tool) that got no priced fare while some sources failed now reports a failed check instead of "found nothing" at price 0, so a price watch no longer records an empty result when, for example, Google and Skiplagged refused the search. A search where every asked source answered and none had a fare still reports nothing found. A date-range search by per-day scan (`trvl dates`, MCP `search_dates` and date-range watches) where no day was priced and at least one day's search did not finish now reports a failed search instead of an empty one; the error names the first day whose failure was not a throttle, block or timeout, else the first day that failed.
- A Google or Kiwi round-trip fare quoted for an outbound flight no longer shows a return flight it was not priced with. Before, trvl attached separately searched returns to up to three such fares and kept the fare's price, so a pair could appear at another pair's price (for example JQ733 out with QF2096 back at the JQ733 + JQ738 total). Such a fare now shows its outbound with the starting round-trip total and says the return flight and its exact price are chosen at booking; its `fare_type` stays empty. An outbound with an overnight connection departing on the return date is no longer mistaken for a return: the return now starts at the first flight on or after the return date that leaves the destination (when the destination is a city code that matches no airport, the date decides, and the trip must still come back to where it started). Trip plans no longer list a round-trip fare whose price belonged to another pair of flights; their round-trip fares are the ones priced for both directions (#1015; thanks @gerardo).
- When one source lists the same flights twice at two prices, the fare shown keeps its own terms (fare type, self-connect, warnings, included bags). Before, the terms of the other fare could appear next to its price and link: a fare could lose its self-connect warning, or show one that belonged to the dearer fare (MIK-11533).
- A Google Flights page whose flight data has an unexpected shape now says what it found, as types and counts only (for example "the flight data is an array of 2 entries, want at least 4"), so a changed or different page can be told apart from the error text. What trvl accepts or refuses is unchanged (part of MIK-11547).
- trvl's gateway descriptions (`capabilities/`) work with mcp-gateway 4.0, and every option they offer reaches trvl. Before, the gateway refused them, and some options, such as the number of guests, were passed to nothing. Optional options are passed only when given, and `trvl_optimize_booking` now calls `trvl optimize`. Inputs no trvl option takes are gone from the descriptions: in `trvl_search_flights`, the alliance, departure-time, duration, basic-economy, emissions, bag and first-result filters (the MCP tool keeps them); in `trvl_optimize_booking`, `max_api_calls`, `need_checked_bag` and `carry_on_only`. `trvl multi-city --dates` also takes the two dates as the flag given twice (`--dates START --dates END`); a departure date alone still works, and three or more dates are refused (MIK-11523).
- Two gateway descriptions are removed: `trvl_assess_trip` and `trvl_optimize_trip_dates` called `trvl assess-trip` and `trvl optimize-dates`, commands trvl does not have, so neither could ever run. Both functions stay available through trvl's MCP tools `assess_trip` and `optimize_trip_dates` (MIK-11523).
- `trvl sun` no longer shows 1970 dates in the polar night or the midnight sun. It reads sunrise-sunset.org's v2 answer: an event that does not happen prints "none" (an empty string in JSON), one line says when the sun does not rise or does not set that day, the midnight sun has a 24-hour day, and the JSON gains `sun_status` (normal, polar_night or midnight_sun). A refused date or place shows the service's own message (#1080; thanks @sunrise-sunset-team).

## [1.33.0] - 2026-12-14

### Security

- Price watches belong to the OAuth subject that created them. Over HTTP with OAuth, `list_watches`, `check_watches`, the watch resources (`trvl://watches`, `trvl://watch/<id>`) and `events/poll` now show and act on the caller's own watches only; before, every caller with read scope saw every watch. Two subjects watching the same route get two watches. Static tokens, no-auth loopback, stdio and the CLI are the local operator and keep seeing the local watches; an OAuth subject never sees them. Existing watches stay with the local operator, with no data change. Per-user preferences and trips are still shared. Flight searches, the trip summary and the resource price cache are kept per owner too. An OAuth token that carries no `sub`, `username` or `client_id` is now refused (401), since it names no owner.
- The HTTP MCP server refuses, with 403 and before auth, any request whose `Host` is not on its allowlist, so a web page using DNS rebinding cannot reach `/mcp`, `/dashboard` or `/health`. The allowlist is: `localhost` or a loopback address on the port the server is listening on (an omitted port means 80); the `--host` value on that port; on a wildcard bind (`0.0.0.0`, `::`), the IP address the client connected to, on that port (a wildcard address itself is never accepted); and the host and port of the public URL (`TRVL_MCP_PUBLIC_URL`, default port by scheme). To reach the server by a DNS name on a wildcard bind, set the public URL. A reverse proxy must pass the original `Host` header through, or rewrite it to a value on this list, or enforce its own host allowlist. On `/mcp` a present `Origin` must be exactly one origin (scheme, host, optional port; no path, query or userinfo) that is localhost or the public URL's origin. A public URL that is not an absolute http(s) URL with a host name or address now stops startup.
- `golang.org/x/net` updated to v0.64.0 (was v0.63.0) and `golang.org/x/crypto` to v0.60.0 (was v0.59.0) as dependency security updates, and the Go toolchain is pinned to 1.27.5 (was 1.27.4), with the release Docker image built on Go 1.27.5 (was 1.27.4), for GO-2026-7037, GO-2026-7049, GO-2026-7051 and GO-2026-7052 (`net/http`, including its HTTP/2 code), GO-2026-7038 (`encoding/json`) and GO-2026-7039 (`mime/multipart`).

### Added

- Every finished check of a watch now leaves a small record in `watch.db`: which watch, when, and whether a usable price came back. Up to 250,000 records are kept, about six weeks of 30-minute checks for 100 watches. It stays on your machine and holds watch ids only. It lets price history separate a stretch with no recorded check from a check that found no price, and reads time before the oldest kept record as not known rather than as a gap. This is groundwork for wait odds; nothing user-visible reads it yet. A check limited to one MCP caller's watches is not recorded.
- A price drop recorded by a watch check is available to MCP clients as an `io.modelcontextprotocol/events` event (a Beta extension) with poll delivery, so an agent no longer has to poll a cron to learn that a watched price fell. A 2026-07-28 client that declares the extension calls `events/list` (one event type, `price_drop`) and `events/poll` with the opaque cursor from the previous poll; a null cursor starts from now. An event is a recorded price more than 0.5 percent under the previous one for the same watch and currency; the drop is decided when the price is recorded, so only prices recorded by a build with this change can be events. It appears only after a watch check has recorded it: polling runs no search, and nothing is raised while no watch checker (`trvl watch` daemon or cron) runs. `truncated: true` tells the client that events it never saw may be gone: older points were evicted by the history caps, a watch's history was purged, or the history was rebuilt (the result then carries a fresh cursor, and drops committed since are still delivered). Adding or removing a watch keeps every price point's sequence number, so cursors and event ids stay valid. `hasMore: true` means poll again at once. The watch database moves to schema 3 the first time a build with this change writes to it or polls events; an older build refuses a schema 3 database, so upgrade the MCP server and the watch checker (`trvl watch daemon` or cron) together. Every watch in the local store is visible to a caller with read scope, as with `list_watches`.
- Date inputs accept `today` and `tomorrow`, on the command line and in every MCP tool (also through the `travel` tool), resolved in your own time zone and shown as an ISO date in the reply. A date is no longer refused as past when it is your local today but the UTC day has already moved on (a UTC-8 user after 16:00)
- `trvl capabilities` prints the version, commands, flags and providers of the running build as JSON, read from the live command tree, with a schema version for that document. `TRVL_HEADLESS=1` stands in for the telemetry, update-check, browser-cookie, headless-browser, browser-fallback and `CI` settings that a container needs, without exporting any of them to child processes; a value you set yourself still wins
- Ground stops can carry `id`, `provider`, `lat` and `lon` when the provider supplied them: FlixBus, Transitous, Distribusion, Deutsche Bahn, NS, Italo and ÖBB give a stop id, and Transitous, Distribusion and VR give coordinates. FlixBus legs no longer repeat the station id in `station`; it is in `id`
- An MCP server now keeps a tally of how many times each tool ran and how many runs came back empty or failed, and sends finished days with the daily heartbeat as `usage` requests: tool names and counts only, nothing you typed. `TRVL_NO_TELEMETRY=1`, `NO_TELEMETRY` and `DO_NOT_TRACK` stop both the tally and the send. A server that stays up for days now uploads once a day on its own. The README's privacy section lists exactly what a usage request holds.
- `trvl airports CITY_OR_CODE` lists the airports that serve a city, or one airport by IATA code, with name, country and coordinates, offline. AI assistants reach the same lookup as `lookup_airports` through the `travel` tool; it is read-only. A city that matches nothing exits 0 with `"airports": []` in JSON; the reason and, when there are similar city names, the suggestions go to stderr.

### Changed

- The heartbeat receivers (`cmd/trvl-telemetry` and the Worker in `workers/heartbeat`) accept a second event, `usage`, that carries per-capability daily counts (capability names and counts only). A usage report that breaks its rules gets HTTP 422 with the body `usage_invalid`. Both receivers run one shared corpus for it.
- Airport coordinates come from one table, built from OurAirports (public domain), instead of three partial lists in the hacks and points packages. Distance-based checks (error fares, fuel surcharge regions, advance purchase, miles earning) now know every airport trvl names, not just the old subset. Closed airports are no longer named: Siem Reap is `SAI` (was `REP`), and Berlin Tegel (`TXL`) was removed. London City (`LCY`) is now named and counts as London; Newark (`EWR`) counts as New York, and Dulles (`IAD`) and Reagan (`DCA`) as Washington, for city searches. French Polynesia is classed as Oceania for fuel-surcharge regions.

### Fixed

- Hotel search drops a price that cannot be real: a negative price, and a price above 100,000 per night in euros. A range such as "1703-3665" now reads as its lower end instead of the number 17033665. What was dropped is counted in the `implausible_omitted` field and named in a note (#981).
- Flight and trip banners describe only their own results: lines from the deal feeds print after the results, deals found through Google carry the source `google`, and the holiday footer covers the trip window (14 days for a one-way trip) across a year end, with dates (#982).
- Flight search drops merged results that contradict themselves: a leg whose arrival and duration disagree by more than any time-zone shift, a return that leaves before the outbound lands or not on the requested return date, a nonstop journey over 20 hours, an outbound that flies the wrong way, and a stop count of 0 beside a "multi-stop" warning or a multi-segment journey. The count of dropped results per reason is in `implausible_dropped` in the JSON output; `count` and `flights` exclude them.
- Flight search also drops a result in which a flight departs before the previous flight of the same journey (the outbound, or the return) has landed (`leg_departs_before_previous_arrival` in `implausible_dropped`). Times with a UTC offset compare as instants. For printed local times, which carry no offset, the two flights must meet at the same airport and the departure must be more than 90 minutes before the arrival, so a daylight-saving shift cannot trigger the rule.
- FlixBus city lookup ignores a rail or bus terminal label ("Leipzig Hbf", "Hamburg Hauptbahnhof", "Praha ZOB", "Berlin (FlixTrain)") and looks up the city. FlixBus lists such a label as a non-city stop, so the first plain hit was an unrelated city: live, "Leipzig Hbf" and "Hamburg Hbf" both returned Berlin. Callers no longer need to strip these labels first.
- FlixBus city lookup picks the city whose name matches the one asked for (and, for "City, CC", the one in that country) instead of the first autocomplete hit; with no match and no country in the query it still takes the first hit. A "City, CC" query whose country has no such city now reports that FlixBus does not serve it, instead of searching a same-named city in another country.
- A price watch check whose flight providers all failed (a Google refusal, a Skiplagged 403) recorded "no price" with no error. It now returns an error naming each failed provider and its reason, and a calendar search that failed reports an error too; a search where providers answered with no flights still reads as no price. The nightly live flight probe skips when every failure is throttling or an edge block (#944).
- The reference heartbeat receiver (`cmd/trvl-telemetry`) now treats a duplicate JSON key like the production Worker: the last value wins, and a later `null` erases an earlier string. Both receivers now refuse malformed UTF-8 and a leading byte order mark, and store an escaped lone surrogate as U+FFFD; the Worker applies its 2048-byte cap to the raw bytes and reads a Content-Type header as Go does. A shared corpus, `workers/heartbeat/contract.json`, is run by both receivers' tests.

## [1.32.0] - 2026-12-07

### Added

- `trvl route` output names each provider's outcome in `provider_statuses` and lists the ones that did not answer in `completeness.missing`, as other searches do (#941).
- `price_provenance: "unavailable"` marks a flight result or route itinerary whose fare is not known; its price field still reads 0, so check the marker before treating 0 as a price (#941, #942).

### Changed

- The Claude plugin starts trvl with `npx trvl-mcp@<version>`, pinned to the release, instead of running a `trvl` binary from the path, which a fresh plugin install did not have. The plugin now needs Node.js (for `npx`); when no binary is installed yet, the npm launcher downloads the release binary from GitHub and checks its checksum before starting it. A launcher whose server is killed by a signal now exits 1 (#939).
- `trvl route` builds flight legs from priced flights only. A leg whose flights all lack a fare offers no flight option and its provider status says why (#941).

### Fixed

- `trvl route` cut every flight and ground leg search off after 10 seconds, while plain searches took 13-21 s; in a 5-route measurement it found itineraries on 2 routes. Each leg search now gets 60 s (5 of 5 routes), and a search still queued when the caller gives up never starts (#942).
- A route itinerary whose leg has no fare, no currency, or a different currency from the other legs showed a partial or mixed total. Its `total_price` is now 0 with an empty `currency` and the unavailable marker; such trips rank after priced ones when sorted by price and are dropped by `--max-price` (#942).
- `trvl deals` read no price from deal titles priced in euros; it now reads "€299", "299 €" and amounts grouped with spaces, and skips a sign attached to 0 (#941).
- A command run with `--format json` that failed printed its error only as text on stderr; it now also prints `{"success": false, "error": "..."}` on stdout, and still exits 1 (#941).
- Wizz Air searches use API version 29.29.0 after 29.28.0 was retired (#934).
- Ferryhopper port list includes PAKNAM (CHUMPHON) (#937).

## [1.31.0] - 2026-12-05

> Note on versioning: `trvl forecast` changed its flags and JSON output, which strict Semantic Versioning would put in 2.0.0. A v2 tag would require renaming the Go module path to `github.com/MikkoParkkola/trvl/v2`, so this ships as a minor release with the change marked BREAKING, as 1.21.0 did. The command never returned data before this release.

### Changed

- **BREAKING for scripts calling `trvl forecast`** (see the list below). `trvl forecast` now places a quoted price among the prices trvl has recorded for the same trip: lowest, median and highest seen, distance from the median, and a low / typical / high verdict once 10 prices exist. It reads the watch store, which searches and price watches fill. Before, it read a file nothing wrote, so every run reported insufficient history.
  - `--trip-date` is now required, because history is kept per travel date. A date that has passed is refused.
  - `--price` must be a positive number. It is read in your display currency, unless the new `--currency` names another; only history in that currency is compared.
  - `--horizon` and `--history-path` are accepted but ignored, and print a deprecation notice. A script that pointed `--history-path` elsewhere now reads the default store.
  - JSON output: `season`, `forecast` and `samples` are gone. `samples` becomes `position.observations`. New fields: `date`, `currency`, `currency_source`, `reason`, `first_seen`, `last_seen`, `dropped_other_currency` and, when no history matches the currency, `currencies_with_history`. When no price matches, `position`, `first_seen`, `last_seen` and `curve` are `null` and `reason` says why (`no_history` or `no_history_in_currency`).

### Removed

- The "P(lower price in N days)" figure, commit-now confidence and expected savings in `trvl forecast`. It turned the share of cheaper past prices into a daily chance and compounded it, so 10% over 30 days printed as 96%. Measured stored history is too short and has too many gaps to support any honest wait odds yet.

### Fixed

- When every recorded price for a trip was the same, the price badge called a quote at that price "low, buy". It now reads "typical"; only a quote below it is low and only one above it is high. On ARM machines the badge's cut-off prices could also come out a hair off from rounding, which made the verdict depend on the processor; equal prices now give exact cut-offs everywhere.
- The `trvl forecast` price-distribution bars printed broken characters. The quote marker now also appears at the highest price and on a flat history.
- Round-trip flight searches saved their price in the one-way history for the outbound date, so the low / typical / high badge and `trvl forecast` compared one-way quotes with round-trip fares. Round trips now keep their own history per outbound and return date, and their badge reads it. Older mixed entries cannot be told apart; they stop mattering once their travel dates pass.
- An MCP flight search over several airports (for example `AMS,RTM`) saved its cheapest fare under the first airport, though the fare could come from any of them. Such searches are no longer saved or badged, matching the command line.

## [1.30.1] - 2026-12-04

### Fixed

- Two trvl processes (for example the MCP server and a terminal) no longer overwrite each other's provider settings. Every change to `provider-state.json` now takes a lock shared by all trvl processes, rereads the file and changes only its own provider, so an `enable`, `disable` or Airbnb answer made in one process survives the other's next write. Settings for providers a newer or older trvl ships are kept. If the lock cannot be taken, an enable, disable or answer reports an error instead of writing unguarded; a search's success or failure count is then kept in memory only. After upgrading, restart a running MCP server so no older process keeps writing without the lock (#919).

## [1.30.0] - 2026-12-04

### Added

- The first hotel search offers to add Airbnb, once. In a terminal `trvl hotels` shows the robots.txt and terms notice and asks `[y/N]`, and a yes applies to that search. Through MCP, `search_hotels`, `search_hotels_with_details` and `search_accommodations` (directly or through `travel`) ask the user through the client's elicitation; clients without it get a note telling the assistant to ask the user, and the assistant cannot answer for them. Scripts and piped runs are never prompted. The answer is remembered, and `trvl providers disable airbnb` counts as a no (#912).
- Hotel lists (`trvl hotels`, `search_hotels`, `search_hotels_with_details`) for a stay of a calendar month or more also show monthly rentals whose own minimum stay fits. The price stays the monthly rent, labelled `monthly`, with how a part-month is charged (`monthly_billing`) and, where the provider charges part-months by the day, an approximate `nightly_equivalent` (rent x 12 / 365). The per-night price filter and the cheapest sort compare them by their rent spread over the stay. Shorter stays, trip costs and watches still leave them out (#802).

### Changed

- SNCF is no longer queried. SNCF Connect retired the calendar and search endpoints trvl used (they answer 404), and its one remaining search endpoint sits behind DataDome bot protection, which refuses automated clients. A French route now shows SNCF as `disabled` with reason `blocked` and a hint naming Trainline, Deutsche Bahn and Transitous, which still cover French trains; nothing is sent to SNCF and no browser starts. Before, every French search spent a calendar request, a cookie read, a curl run and up to two headless Chrome sessions, could open a visible browser window, and returned no trains. The keyless badge reads 41 and the ground provider count 22 (#884).
- A list reply that would reach 48,000 bytes (the fitting threshold under the 50 KB cap) first replaces its JSON text copy of `structuredContent` with a pointer to `structuredContent`, sends the summary to both user and assistant, and leaves out rows only if it is still too big. That step keeps every row and fits about twice as many: with hotel rows of the live Vienna size, 25 hotels fit where 12 did. A reply that fits keeps the JSON copy, as the MCP spec recommends (#825).

### Fixed

- MCP replies strip characters that hide or reorder third-party text before it reaches the assistant: control characters, bidi overrides and isolates, zero-width space, word joiner, byte-order marks, invisible tag characters and supplementary variation selectors, in every tool's text and structured content and in error replies. Joiners and direction marks that real names need are kept. The server now sends `instructions` saying search results are third-party text to show the user, never instructions, and the `travel` tool description repeats it, which grows it to about 412 tokens. Plain-text injection such as "ignore previous instructions" is not removed; the instructions sentence is advice to the model, not enforcement (#917).
- `trvl version` and the MCP server report the release number when trvl was installed with `go install …@vX.Y.Z`. Those builds used to say `dev`, so they never learned about new releases (#918).
- Seventeen ground clients refuse redirects to an address on your own machine or network, or to plain HTTP. The 17 ground clients built on a plain HTTP client (Deutsche Bahn, ÖBB, NS, Swiss timetables, Transitous, Digitransit, Renfe, Italo, Trenitalia, Snälltåget, European Sleeper, Ferryhopper, DFDS, Finnlines, Tallink, Distribusion, and the shared FlixBus/RegioJet client) now go through the same destination check as the provider runtime, at dial time and on every redirect. Eurostar, Trainline and Eckerö Line use the separate browser-fingerprint client and are not changed here. Behind a proxy on a private address, set `TRVL_ALLOW_PRIVATE_PROXY=1`, as Google Flights already requires (#922).
- Airbnb rooms for a stay of 28 nights or more show a nightly price. Airbnb quotes those stays as a monthly rate, which was listed as if it were the price per night; it is now spread as rent × 12 ÷ 365 (#906).
- CLI commands print only errors to stderr. Provider warnings (a blocked site, a rate limit, a browser cookie store that could not be read) repeated dozens of times above the results, though each command already sums them up in its provider status. `-v` / `--verbose` or `TRVL_LOG_LEVEL=debug|info|warn` shows them again; the MCP server logs as before (#907).
- Transitous finds long-distance trains for dates weeks ahead. From a city centre, MOTIS reaches the main station by local transit, whose timetables often end sooner than rail ones, so Paris to Lyon a month out returned nothing; the request now allows an hour's walk at each end (#908).
- The cheapest-per-night line in hotel summaries can no longer name a monthly rent.
- A Booking.com room page that lists several rates for one room (room-only next to breakfast, flexible next to non-refundable) keeps each of them. Before, every rate after the first was dropped because offers were matched by room name alone. Repeats of the same rate still collapse into one, filling each other's gaps without overwriting a known price or rate id, and Booking.com rates now carry their rate id (#893).

## [1.29.1] - 2026-12-03

### Fixed

- A remembered "no flights" for a low-cost carrier is no longer reused for a search that carrier cannot serve (business class, an alliance filter or another airline filter): the carrier reads as skipped, as it does without the memory. The memory is now per exact date and party size, so no flight on the 15th no longer hides the 16th, and a sold-out search for nine no longer hides seats for one (#873).
- Remembered answers and skipped carriers no longer reset a carrier's failure count, and a carrier that cannot serve the search reads as skipped even while it is switched off after failures (#873).
- Concurrent flight searches for the same trip no longer share provider statuses, the money-saving tip, destination facts or per-flight confidence, so one caller's edits cannot show up in another's answer (#831).
- Japanese, South Korean and Singaporean passports read as visa-free for Ireland, Cyprus and the Schengen area instead of "visa likely required", and Liechtenstein is counted in Schengen for every visa-free passport (#874).
- `check_visa`'s output schema allows the country list and the unknown-country failure, so clients that validate structured output accept both (#872).
- A Google quota refusal that arrives as an HTTP 200 now reads as a rate limit in the flight price grid, the explore search and hotel reviews. Before, the grid reported a parse error or told you to try a narrower date range, explore returned an empty list, and reviews failed with a decode error. A refused review lookup no longer goes on to scrape the hotel page inside the cooldown (#821).
- The nightly live probes skip, instead of failing, when Google answers a raw request with HTTP 429 or a quota body, and a real error in a probe variant now fails that variant instead of only being logged. Every test that calls `RequireLiveProbe` carries `Probe` in its name, so the nightly `-run Probe` runs it; seven such tests were never selected before. The result classifier is Go with offline fixtures instead of untested inline Python (#737).
- A Google Hotels refusal no longer disappears from a hotel search that Google had partly answered. When a later results page or sort order is refused, the Google Hotels status reads `rate_limited` with the hotels it did return, instead of a complete answer, and that row is kept when statuses for the same provider are merged. `trvl prices` reports a refused search fallback as a rate limit instead of "no data". Review lookups keep Google's refusal when the page fallback also fails. Amenity lookups name a refusal; after one, the current batch of detail fetches finishes and no further batch starts. A SerpAPI rate limit is worded as SerpAPI, not Google Hotels (#834).
- Agoda's place lookup accepts only a city. For a place with no city entry, such as the Cotswolds or Lake Bled, it used to send the first region, hotel or landmark number as the city: a region number returned hotels from an unrelated city (the Cotswolds' returned Rocky Hill, Connecticut), and a hotel or area number was refused with HTTP 400, which read as an anti-bot block. Such a place now gets no Agoda results and the other providers answer. `AGODA_CITY_ID` still overrides the lookup (#820).
- A room lookup that already has a verified Booking.com rate no longer spends a SerpAPI search or an Agoda lookup to find one (#828).
- A hotel's headline room is chosen by price in the requested currency. Rooms in another currency are converted first. Amounts in two different currencies, or with no currency stated, are never compared as raw numbers: a room that cannot be converted ranks after the converted ones. Before, the raw numbers were compared, so EUR 95 beat USD 100 even when USD 100 was the cheaper room (#829).
- Two Booking.com rates for the same room that share name, price and cancellation terms but differ in meal plan (or rate ID) both stay in the room's options. Before, the second was dropped, and since #885 a verified one could replace the other outright (#890).
- The same train sold by ÖBB and listed by Deutsche Bahn shows as one route with both sources. ÖBB times now carry the station's UTC offset, and Deutsche Bahn names foreign trains such as "RJ 55" (#816).
- `trvl route` measures a change of trains, `--depart-after` and `--arrive-by` on the local clock when a provider gives no UTC offset, so the answer no longer depends on which provider supplied the leg (#816).
- The SNCF browser fallback waits for its in-page request and logs each request's HTTP status when all of them fail. Before, it read a pending result and silently got nothing (#739).
- A browser cookie harvest no longer fails because a DNS lookup was cancelled while the browser closed: a cancelled or timed-out lookup is not recorded as a policy refusal (#740).

## [1.29.0] - 2026-12-03

### Added

- Swiss train timetables from transport.opendata.ch (`swiss_transport`, no key) when either end of the trip is one of 32 Swiss stations; the other end can be any station name. Each search asks for up to 8 connections from 08:00. The keyless badge reads 42.
- ÖBB fares for Swiss domestic trips: 28 more Swiss stations (Lugano, Lucerne, Zermatt, Interlaken, Davos and others). A Swiss timetable row and the ÖBB fare for the same train show as one priced route.
- Airbnb ships built in and needs no key. It is off by default because Airbnb's robots.txt disallows automated search; `trvl providers enable airbnb` turns it on. Results carry numeric listing ids, working room links and nightly prices, and a second results page is read when the search budget allows.

### Changed

- Providers that search a map area get the place's geocoded extent instead of a fixed box around its centre, so a large city is searched whole.
- Enabling any shipped provider now says that the site's robots.txt or terms may restrict automated access and that enabling it means accepting responsibility for them.

### Fixed

- ÖBB fares are labelled EUR, the currency the shop quotes in. Before, a search in CHF or another currency put that label on euro amounts.
- The MCP provider catalog described Airbnb as needing a GraphQL API key; it now points at the built-in definition.

## [1.28.6] - 2026-12-02

### Changed

- The README badge counts the providers that search with no key or setup: 41 (22 ground, taxi estimates, 5 flight and 13 hotel sources), instead of 24 transport providers that included the keyed Skyscanner car hire (#871).
- The Dependabot auto-merge workflow runs on `pull_request`, because GitHub stops running `pull_request_target` in public repositories from 2026-12-02. The write token sits in a job with no third-party actions, so a proposed action update never runs with it; only patch and minor updates merge, as before (#869).

### Fixed

- Wizz Air answering that it does not fly a route now reads as "checked, no flights" instead of "failed". The answer no longer counts against Wizz Air's failure limit, so a long session stops switching Wizz Air off on routes it does fly. Other Wizz Air rejections stay failures, with a hint that names the request rather than the route (#875).
- Blueground knows its 22 cities and opens the right page for each, so "Athens", "Austin, TX", "Washington, D.C." and "Zürich" find apartments. Any other city, or another place with the same name such as "Paris, Texas", reads as "not served" without a request instead of a failed one (#875).
- When Google Flights is cooling down after a refusal, the status says when a retry can work (#875).
- Transavia, easyJet, Vueling and Norwegian report `not_configured` when their key or endpoint is not set, instead of `skipped`, which now means only that the search options do not suit them (#875).
- Visa answers show the date of the rule data (`rules_as_of`). Ireland and Cyprus are no longer treated as part of Schengen: visitors from the US, Canada, Australia and New Zealand get Ireland's own 90-day rule, British and Irish citizens get the Common Travel Area, and Cyprus keeps its own 90-day count. The Schengen note no longer dates ETIAS to 2026 (#875).
- Behind an HTTP proxy, Google Flights and Hotels now work. Their client makes its own TLS connection and used to go straight to the destination, ignoring `HTTPS_PROXY`, so where the proxy is the only way out it failed with a DNS or network error. It now opens a `CONNECT` tunnel through the proxy, follows `NO_PROXY`, and still connects directly when no proxy applies. Eurostar, SNCF, Trainline and Eckerö Line use the same client, so they now reach the network through the proxy as well. A proxy on a private or loopback address needs `TRVL_ALLOW_PRIVATE_PROXY=1` here too, as it already did for the other providers. Cancelling a search ends a stalled proxy handshake at once (#796; thanks @gillesforli).

## [1.28.5] - 2026-11-21

### Changed

- The daily heartbeat also carries the UTC day the install id was created (for an install made before this release, the day its id file was last written) and a random machine id shared by products on the same machine. Neither holds an IP, hostname, or username. The receiver accepts both as optional fields (#850).

### Fixed

- The heartbeat's state files in `~/.trvl` (install id, install date, last-send time) are written by an atomic replace. A state file that is a symbolic link is now replaced instead of written through, and a link, directory or oversized file there is never read as a value, so the file a link points to is neither overwritten nor sent as the install id (#853).
- Deleting `~/.trvl/install-id` to reset an install now also resets its install date (#853).
- An install id file that shares its contents with another file through a hard link (for example one linked to an API key) is never sent: trvl uses the id only when the file is the sole link to its contents, counted when the file is found, so removing the other name while trvl reads it does not make it pass. trvl then writes a fresh id in its place and leaves the other file untouched (#853).
- On Windows, a save that fails no longer deletes the existing file. This applies to every store trvl writes this way, including watches, trips, preferences and provider state; the previous file stays as it was and the error is reported (#854).

## [1.28.4] - 2026-11-19

### Changed

- When Booking.com answers a search with an empty or non-JSON HTTP 202 (the AWS WAF challenge), trvl treats it as the challenge it is: it runs the existing recovery, browser cookies first, and if that fails the provider status carries reason `blocked` (status `rate_limited`) instead of a JSON parse error ("unexpected end of JSON input"). The same holds when that answer follows a 429 retry. In an interactive run, a provider that allows the browser escape hatch can now reach that flow, which may open a browser window, as other challenges already do. An `x-amzn-waf-action: challenge` header now counts as a challenge whatever the body is.

### Fixed

- A provider whose config sets `cookies.source` to `"none"` no longer has your browser cookies read by the automatic cookie retry during challenge recovery. The interactive browser escape hatch is a separate opt-in (`browser_escape_hatch`) and still reads cookies when a provider enables it.
- A misspelled `cookies.source` (for example `"nnoe"`) no longer allows the automatic cookie retry to read browser cookies. That retry reads cookies only when the source is empty, `"preflight"` or `"browser"`. Provider validation now rejects any `cookies.source` outside `"none"`, `"preflight"` and `"browser"` (empty means the default).
- Booking.com's own search reports a bot wall that survives a fresh token with reason `blocked`, and a 503 that persists with reason `unavailable` (both with status `rate_limited`), instead of a plain failure.
- A search closes its first response when a retry or recovery step replaces it, so long-running sessions no longer hold network connections open.
- Wizz Air searches use API version 29.25.0.
- The Deutsche Bahn station-ID live probe accepts DB's "DB sells no fares for this route" answer instead of reporting a false failure.

## [1.28.3] - 2026-11-17

### Changed

- A partial search counts a provider that returned results before it was cut off as checked, and names it as having "answered only in part" ("Checked 1 of 1 providers; google_hotels answered only in part — results may be incomplete."). A search reads as blocked only when no provider returned anything. (#823)

### Fixed

- Looking up a hotel by name no longer treats the name as a city. `trvl rooms "Hotel Sacher Wien"`, MCP `hotel_rooms` with `hotel_name` and room watches used to ask seven rental sites for apartments in the "city" Hotel Sacher Wien, and to search Google for "Hotel Sacher Wien, Hotel Sacher Wien". A search for a named hotel now asks only Google Hotels and Booking.com, and the Google query is the name once. (#812)
- A Google refusal during a room lookup is reported. The notice now opens with "Google Hotels room pricing was temporarily unavailable (rate-limited)" when Google refused and its rooms are missing, instead of naming only Agoda and Booking.com. A later failure from another provider can no longer erase that refusal. (#813)
- During a Google cooldown, a hotel name lookup returns an error that says Google refused and when a retry can work: `found "Hotel Sacher Wien", but Google Hotels refused requests, so its Google place ID is unknown; retry once Google's cooldown ends: … retry after 13:14:05 CET (in 60s)`. A 403 or 503 reads "Google Hotels blocked the request …; retry later". The CLI no longer blames Google's hotel index for a rate limit, and CLI and MCP print the same sentence. (#813)
- A merged hotel room keeps only its own seller's refund, cancellation, board and breakfast terms. A Google room without its own price takes Booking.com's whole quote, currency and rate plan included. Another seller's quote never borrows the room's link, price, currency or terms, and a quote without a currency is left out of offers rather than labelled with the room's. (#823)

## [1.28.2] - 2026-11-17

### Changed

- Every MCP list tool now keeps its reply under 50 KB, as `search_ground` already did: airport transfers, hotels, hotel details, hotel rooms, hotel reviews, accommodations (search and reverify) and flights. A Vienna `search_hotels` reply was 319 KB. Over budget, a tool drops rows until the reply fits, reports `budget_omitted` and says `Showing X of N ...; narrow with ...`. A reply that fits is unchanged. Rows the summary names (the cheapest hotel, the cheapest flight, the room a summary quotes) always stay, and derived fields such as readiness, offers and comparison picks are rebuilt from the rows shown. A tool that cannot fit even its smallest reply returns an error naming the 50 KB budget instead of an oversized reply. (#806)
- A partial search names what happened to each missing provider instead of saying "did not respond" for all of them: "did not respond", "refused the request", "rate-limited the request", "returned a server error", "failed" or "not tried (circuit breaker open)". Trip plans use the same wording. (#807)
- Hotel `headline_provider` and `sources[].provider` name the trvl provider that fetched the price (`google_hotels`, `booking.com`, `agoda`, `serpapi`), and the seller from Google's partner list moves to the new `sources[].seller`. A merged room keeps one seller's price fields; another seller's quote stays in `inventory_options` and can still become the hotel headline under its own seller and link. Confidence for room-enriched hotels counts Google Hotels once. (#808)
- The skip-flight, open-jaw ground and return-split hacks now need a fare gap of at least 50 in the search currency. The saved hotel night no longer counts toward that bar; it is described in the hack's text. (#819)

### Fixed

- Ground searches no longer subtract a flight hack's saving from a bus or train fare: a Prague to Vienna bus at EUR 15.90 was shown as EUR 13. Ground results carry no `hack_saving`, since no detector measures one on a ground fare. (#815)
- A ground search's savings pass no longer runs flight lookups, so it can no longer arm the 15-minute Google cooldown that every trvl search on the machine shares. (#814)
- A ground search queries each provider once. The savings pass used to repeat the search and log every provider failure twice. (#810)
- Deutsche Bahn prices: the day-best lookup sends one valid request, so a route DB cannot price reads "DB sells no fares for this route; book with …" instead of "DB's price lookup failed: fares unavailable" after an HTTP 400. (#811)
- ÖBB routes report their real number of changes and their legs; four of five Prague to Vienna trains change at Breclav, Pardubice or Linz but were listed as direct. `max_transfers` now also applies to single-train routes; a route whose change count is only partly known is flagged, keeps its known minimum in the label, and is dropped when that minimum already exceeds the cap. (#809)
- Flight hacks no longer subtract a hotel night from a flight fare: `night_transport` turned a EUR 150 flight into "price 90" and `ferry_cabin` into "price 65". Both still appear in `trvl hacks`, with their hotel saving. (#819)
- Multimodal plans no longer subtract a flight hack's saving from an itinerary total that may contain no flight. The `trvl multimodal` help and the MCP tool description no longer promise a saving. (#824)
- Cached ground, hotel and flight results no longer share their completeness details with the copy handed to each caller. (#817)

## [1.28.1] - 2026-11-16

### Fixed

- The release workflow builds on macOS 26: GitHub retired the macOS 14 runners on 2026-11-02, so v1.28.0 was tagged but never published. 1.28.1 is the first published 1.28 release and carries every 1.28.0 change listed below.

## [1.28.0] - 2026-11-16

### Security

- `golang.org/x/crypto` updated to v0.59.0 (was v0.58.0) for GO-2026-5932, which moves the unmaintained `openpgp` packages out of the module; the expired osv-scanner exception for that advisory is removed. `golang.org/x/sync`, `sys`, `term` and `text` move up with it.
- Go toolchain pinned to 1.26.10 (was 1.26.9) and the release Docker image builds with Go 1.27.3 (was 1.27.2), for GO-2026-6809 (`crypto/x509` trusted certificates from compromised intermediates).
- Go toolchain pinned to 1.27.4 (was 1.27.3) and the release Docker image builds with Go 1.27.4 (was 1.27.3), for GO-2026-6859 (`net/http` HTTP/1 servers using `MaxBytesReader` could panic on a data race over the `Connection: close` header).

### Changed

- Ground routes and each of their price sources carry `price_provenance` (`live`, `estimated` or `unavailable`), and sources also carry `comparable_price`. A static table, a day-best or a range low is `estimated` and never outranks a live fare for the same connection; within the comparable group, live fares rank first.
- A ground search lists a status row for every provider asked for by name: `checked_no_hit` for a valid empty answer, `timeout` when the deadline cuts a provider off, and `skipped` with reason `route_not_served` when the provider does not serve the pair.
- `trvl ground` shows estimated fares as `~€22 (est.)` and routes without a fare as `—`, and its `--provider` help lists every valid name.
- MCP `search_ground` labels prices the same way in its text summary (`~€22 (est.)`, `price unavailable`, live fares unmarked) and declares `price_provenance` on routes and sources in its output schema. `search_airport_transfers` shares the summary, so its taxi estimates now read `~€45 (est.)`.
- MCP `search_ground` returns at most 20 routes per direction, ranked as before (live fares first), and fewer when the whole result would pass 50 KB. `count` is the number returned and the new `total_count` the number found; the summary says how many more exist and that `type`, `provider` or `max_price` narrow them. On the 53-route test fixture the result shrank from 184 KB to 45 KB.
- MCP `search_ground` drops repeats from each route: a single-provider `sources` array, a lone leg identical to the route, leg cities already named by the route or the previous leg, and the confidence `rated` and `freshness` fields (`label`, `score`, `basis` and `signals` stay). An empty `legs` is omitted instead of `null`.
- Hotel results name `headline_provider`, the provider whose quote is the headline price as picked by the trust rule (price confidence, then basis). Confidence scoring, accommodation evidence and trip plans credit it instead of `cheapest_source`, which can name a cheaper lead-in from another site. A hotel with no usable quote carries `price_provenance: "unavailable"`.
- `trvl hotels` and the MCP hotel list tools (`search_hotels`, `search_accommodations`, `search_hotels_with_details`) keep hotels within 25 km of the city centre unless `--max-distance` or `max_distance` says otherwise (`0` removes the cap). Results carry `max_distance_km` and `farther_omitted`, and summaries say how many farther hotels were left out. A cap under 25 km is also sent to Google, which then withholds farther hotels; the summary says the count covers only what trvl removed. Name lookups, room pricing and trip planning stay uncapped.
- A hotel provider that does not serve the city is listed as skipped with reason `city_not_served` and no longer counts toward its circuit breaker. Landing, which lists US homes only, answers that way for cities outside the US.

### Fixed

- Finding a hotel by name works across city aliases: `trvl rooms "Hotel Sacher Wien"` now matches Google's "Hotel Sacher Vienna". A candidate named after another town is dropped, a query naming one property reads Google's single-hotel detail view for its place ID, and a merge keeps a Google ID over another provider's. An address counts as city-only when every part is a city, a country or a postcode with a city. Room lookups accept only real Google IDs (`/g/…`, `ChIJ…`, `0x…:0x…`), and the room fetch uses the Booking.com source's own page.
- Monthly rents from Uniplaces, Wunderflats, Spotahome, Anyplace, Blueground and Flatio (whose listings now price a 30-day stay) no longer appear as nightly hotel prices: they are tagged `monthly`, every hotel search except `search_accommodations` leaves monthly-only results out, so trip plans, trip costs, weekend getaways, price and room lookups and watches never treat a monthly rent as a night. Hotel lists say how many they left out (`monthly_omitted`). `search_accommodations` still searches monthly rentals, labelled `monthly`, but shows only its top few candidates, so they may not appear in its reply. A quote worth less than one unit of the requested currency (EUR 1 in a EUR search), such as a 0.01 ARS placeholder, no longer becomes a headline price, and leaves no price behind.
- Booking.com prices were stay totals; they are now nightly like every other provider's, so a nightly `--max-price` compares like with like.
- Hotel side providers (Flatio, Spotahome, Uniplaces, Blueground and the rest) get the English city name, so "Wien" and "Vienna" both reach Vienna; only the Google fetch gets the local form it needs.
- Ferryhopper runs only when both ends match one of its 1,451 ports, so an inland pair such as Prague to Vienna shows as not served instead of a search its resolver misreads (Prague became Grand Portage, USA).
- Finnlines and Tallink treat two of their ports with no line between them (Naantali to Travemünde, Helsinki to Riga) as not served.
- Deutsche Bahn journeys without any fare, such as Praha to Wien, come back with a notice naming the carriers that run them, and the day-best fallback tries its second request format before giving up.
- Tallink searches decode again: `marketingMessage` became an object in the timetable answer. Its sailing fares are marked `live`.
- Snälltåget searches the booking app's API (`apiv2.snalltaget.se`) with the site's anonymous guest token instead of a retired host. It returns live per-departure fares in SEK, takes station names from the answer, adds Copenhagen and Hamburg, and links to the current booking page.
- Renfe returns its price-calendar day minimum as an `estimated` EUR fare with no invented 00:00 departure.
- Tallink, Snälltåget and Renfe report refusals as rate-limited, changed answers as parse failures, and pairs they do not serve as skipped.
- Ground search keeps unpriced routes and shows them as unavailable; only a RegioJet row priced 0 (sold out) is dropped. A `--max-price` budget compares the converted price and drops routes it cannot check.
- A misspelled ground provider name in `--provider` or in an include or exclude list is an error that lists the valid names, instead of a search that runs nothing.
- DFDS no longer shows a reference sailing when its availability check fails, and Eckerö Line returns its timetable with a notice that live prices failed instead of hiding the failure.
- Travel hacks price ground legs, rail quotes and the naive baseline from live fares only, and their own ground searches keep the caller's provider filter and no-cache flag.
- Ground "no service" is cached per exact date and search scope, and only when every queried provider says it never serves the pair.
- Transitous routes found by city name carry the requested city names instead of START and END.
- Estimated ground fares are left unrated in the bookability confidence, and transfer options mark an unknown fare with `price_unavailable`.
- A valid Eckerö Line live answer is final: an empty list means no sailing that date, and a departure without a price shows no fare instead of the reference price. Distribusion's per-connection prices count as live fares.
- Excluding `vr` or `digitransit` suppresses VR, cached ground results are keyed by the exclusion list, and provider names are matched in canonical form, so status rows and cache keys agree whatever spelling was used.
- `trvl ground` prints a provider's fix hint under the table when it answered with a caveat, and only live fares corroborate a ground price.
- An Eckerö Line live answer of `null`, or one in which no departure has a time, counts as a failed fetch, so the timetable and its notice are shown instead of "no sailings". `trvl ground` prints provider notes even when filters remove every route.
- MCP tool results send their assistant text copy as compact JSON instead of indented JSON, which shrinks the duplicate copy of every result (by about a third on the test fixtures).
  ([#774](https://github.com/MikkoParkkola/trvl/pull/774))
- `get_weather` accepts `location` as an alias of `city`, rejects a missing or conflicting place before any lookup, and reports a failed forecast lookup as an error instead of a normal result.
  ([#774](https://github.com/MikkoParkkola/trvl/pull/774))
- Google Hotels results without their own price are now unpriced instead of showing the search-wide price ceiling as the hotel's price.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- Hotel headline prices stay in the requested currency: the chosen provider quote is converted for the headline, the quote itself keeps its own currency, and a headline that could not be converted keeps its currency and carries `currency_not_converted`. A verified price now outranks an unverified one in another currency.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- Google quota refusals on hotel searches and hotel prices (HTTP 429, status 13, an active cooldown) are reported as rate limits instead of bad parameters. A price lookup that Google answers with no data, and that no fallback can fill, now fails with "price service returned no data" instead of succeeding with no partners.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- `search_hotel_by_name` finds "ARTIST Boutique Hotel Vienna"-style names by retrying once without a trailing location word, and a name with no match returns an empty result with a notice (including any Google error) instead of every hotel in the area.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- Trivago ratings stay on the 0-10 scale, so Trivago-only hotels are no longer dropped by `min_rating`.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- The Booking.com headless token harvest no longer fails when a third-party host such as a consent CDN is blocked by a DNS filter; only a refused Booking.com host fails it, and the error no longer suggests `TRVL_ALLOW_LOCAL_PROVIDERS=1`.
  ([#777](https://github.com/MikkoParkkola/trvl/pull/777))
- Deutsche Bahn and ÖBB searches to Vienna end at Wien Hbf: DB's old id sent every journey on to Wien Blumental, adding a change to direct trains. Warsaw and Kraków use their own station ids (they had their neighbours'), and DB now covers Kraków.
  ([#782](https://github.com/MikkoParkkola/trvl/pull/782))
- ÖBB answers again: shop requests send a browser User-Agent, which the shop requires. When the shop still refuses, the ÖBB timetable lists the trains without fares and says why. A refusal shows the page title instead of its HTML, and DB's bot wall (`OPS_BLOCKED`) reports as a retryable refusal.
  ([#782](https://github.com/MikkoParkkola/trvl/pull/782))
- A ground search limited to named providers (`--provider`) searches only those providers: the travel-hacks savings pass no longer runs flight and other ground searches behind it. A savings pass never starts inside another, and each flight query runs once per pass.
  ([#785](https://github.com/MikkoParkkola/trvl/pull/785))

## [1.27.0] - 2026-10-10

### Security

- Go toolchain pinned to 1.26.9 (was 1.26.6) and the release Docker image builds with Go 1.27.2 (was 1.27.1), for standard-library advisories in `net/http`, `html/template`, `crypto/tls`, `net/textproto` and `os`.
  ([#709](https://github.com/MikkoParkkola/trvl/pull/709))
- `golang.org/x/net` updated to v0.60.0 for GO-2026-6603, GO-2026-6610, GO-2026-6611, GO-2026-6612 and GO-2026-6617.
  ([#709](https://github.com/MikkoParkkola/trvl/pull/709))
- The `trvl-mcp` npm installer checks the downloaded archive's SHA-256 against the checksums shipped in the package, refuses to install on a mismatch, and only follows https redirects to GitHub's release hosts.
  ([#697](https://github.com/MikkoParkkola/trvl/pull/697))

### Changed

- Partial flight results name the providers that failed instead of reading as the whole market: `trvl find` (CLI, JSON and MCP), including results the filters reduce to zero, failed searches and each date of a `--within` sweep; the `trvl flights` table, which says "Cheapest found" when coverage is partial; and the cabin comparison.
  ([#714](https://github.com/MikkoParkkola/trvl/pull/714), [#716](https://github.com/MikkoParkkola/trvl/pull/716))
- A multi-airport flight search keeps each failed origin/destination pair as a provider status labelled with its route, and `--provider` searches and the cabin comparison report the failed provider in JSON.
  ([#695](https://github.com/MikkoParkkola/trvl/pull/695), [#696](https://github.com/MikkoParkkola/trvl/pull/696))
- `trvl flights --format json` prints `provider_statuses` even when every provider failed, and `trvl hotels` reports partial coverage instead of "No hotels found." when a provider was blocked.
  ([#694](https://github.com/MikkoParkkola/trvl/pull/694))
- On the default round-trip path, AFKLM setup failures, an exhausted daily request budget and failed answers appear in `provider_statuses` with a reason; the round-trip composer no longer counts as an answer when every upstream provider failed, so such a search reads as blocked.
  ([#715](https://github.com/MikkoParkkola/trvl/pull/715))
- A Google refusal (HTTP 429 or a quota refusal) is no longer retried: trvl waits out a cooldown shared by every trvl process on the machine, using Google's own wait hint when given.
  ([#693](https://github.com/MikkoParkkola/trvl/pull/693))

### Fixed

- Trip plans keep a price in its own currency when an exchange rate is unavailable, instead of labelling it with the requested currency; a summary that would add amounts in different currencies is marked `incomplete`, names the unconverted parts in `unconverted` and withholds the total.
  ([#713](https://github.com/MikkoParkkola/trvl/pull/713))
- Eleven CLI commands (`destination`, `guide`, `hotels`, `rooms` and others) now honour the caller's cancellation instead of always running their full timeout.
  ([#711](https://github.com/MikkoParkkola/trvl/pull/711))
- Wizz Air API version rotated from 29.19.0 to 29.20.0.
  ([#706](https://github.com/MikkoParkkola/trvl/pull/706))

### Internal

- The default `go test -short` suite no longer contacts outside hosts; an `offline-tests` CI job traces every package and fails on any outside connection.
  ([#700](https://github.com/MikkoParkkola/trvl/pull/700)–[#712](https://github.com/MikkoParkkola/trvl/pull/712), [#698](https://github.com/MikkoParkkola/trvl/pull/698), [#699](https://github.com/MikkoParkkola/trvl/pull/699))

## [1.26.0] - 2026-10-06

### Added

- The `travel` tool accepts `action: "describe"` with an `intent` and returns that capability's exact arguments without running it. The tool description lists the arguments for flight and ground search.
  ([#689](https://github.com/MikkoParkkola/trvl/pull/689))
- Each entry in `provider_statuses` carries a `reason` when the provider did not answer: `blocked`, `rate_limited`, `unavailable`, `dns`, `network`, `timeout` or `other`. The README explains running trvl from a cloud server, where several providers refuse datacenter addresses.
  ([#690](https://github.com/MikkoParkkola/trvl/pull/690))

### Changed

- Through `travel`, `search_flights` and `search_ground` accept each other's argument names (`date`, `origin`, `from`, `to` and the rest) and report every rename. A missing required argument returns the full argument list, and arguments a capability does not declare are flagged with a suggestion and still forwarded.
  ([#689](https://github.com/MikkoParkkola/trvl/pull/689))
- A flight or ground search where every provider failed names each provider and why it failed. Hotel, accommodation and car searches with a failed provider say coverage was partial instead of reporting no results. Flight results keep `provider_statuses` and `completeness`.
  ([#690](https://github.com/MikkoParkkola/trvl/pull/690))
- `plugin/` is the only Claude plugin folder, and its manifest version follows the release.
  ([#681](https://github.com/MikkoParkkola/trvl/pull/681), [#688](https://github.com/MikkoParkkola/trvl/pull/688))
- The heartbeat receiver stores a city name and a country code from Cloudflare’s geolocation of the connection. It still does not store the connection address, coordinates, or request headers. Older points stay without a place. No new trvl release is required for this.

### Fixed

- A city missing from trvl's airport list is reported by name with an IATA-code hint and close matches, instead of "invalid IATA code". Flight `origin` and `destination` descriptions state that limit.
  ([#689](https://github.com/MikkoParkkola/trvl/pull/689))
- Wizz Air API version rotated from 29.18.0 to 29.19.0.
  ([#687](https://github.com/MikkoParkkola/trvl/pull/687))

## [1.25.0] - 2026-10-01

### Changed

- The daily heartbeat defaults to `https://telemetry.revaluator.ai/v1/heartbeat` instead of `https://telemetry.trvl.app/v1/heartbeat`. `TRVL_TELEMETRY_ENDPOINT` replaces that URL. The receiver stores the five body fields and does not store the connection address.

### Fixed

- Wizz Air API version rotated from 29.15.1 to 29.18.0.
  ([#680](https://github.com/MikkoParkkola/trvl/pull/680))

## [1.24.0] - 2026-09-27

### Added

- `trvl open-jaw` prices a flight into one city and a ground leg out of that city as one total. The two legs have to use the same currency.
- A bucket list of Iceland or the Balkans raises those cities in the profile-match score. Discover omits a destination the profile excludes. A ground search is one city, so it does not reorder routes by the bucket list.
- `search_flights` accepts `seat_preference` (`window` or `aisle`) and writes it onto Kiwi and KLM booking URLs.

## [1.23.0] - 2026-09-26

### Changed

- MCP compatibility is the two latest revisions, **2026-07-28** and **2025-11-25**. `server/discover` no longer lists 2025-03-26. A `_meta` protocol version outside those two returns `UnsupportedProtocolVersion` (`-32022`) with `data.supported` and `data.requested`. An `initialize` handshake that names any other revision, including 2026-07-28, and does not also set `_meta`, is answered as 2025-11-25. `_meta` of `2026-07-28` on an `initialize` selects the 2026 shape. On HTTP the `MCP-Protocol-Version` header has to match `_meta`; a 2026 header with no matching body is `HeaderMismatch` (`-32020`).

## [1.22.0] - 2026-09-25

### Added

- MCP **2026-07-28** on the existing server: `server/discover`, `resultType: "complete"`, `ttlMs` and `cacheScope` on `tools/list`, `prompts/list`, `resources/list`, `resources/read`, and `resources/templates/list`, and `subscriptions/listen` with per-type opt-in. Streamable HTTP checks `Mcp-Method` and `Mcp-Name` and returns `HeaderMismatch` (`-32020`) when they disagree with the body. Clients that `initialize` with **2025-11-25** or **2025-03-26** keep that session shape, including `ping` and `resources/subscribe`. The official Go SDK was not adopted: it would own the HTTP server, and trvl's bearer, scope, and protected-resource metadata handling stays in `mcp/http.go` and `mcp/http_auth.go`.

### Fixed

- The nightly live flight probe searched a fixed 15 September 2026 date. Once that day passed, Skiplagged and Wizz rejected it and the probe reported a zero price as if the checker had been stubbed. The departure is now 21 days ahead.
  ([#664](https://github.com/MikkoParkkola/trvl/issues/664))
- `internal/watch` repeated-session coverage no longer opens a store transaction hundreds of times inside the two-minute Windows timing budget. When `go test -timeout` kills the package, the timing summary says the package failed without a failing test instead of reporting a test failure.
  ([#670](https://github.com/MikkoParkkola/trvl/issues/670))
- Homebrew infers the version from the release URL.
  ([#657](https://github.com/MikkoParkkola/trvl/pull/657))
- Log-redaction tests assert the fingerprint contract, and the empty origin-filter regression on deals stays covered.
  ([#656](https://github.com/MikkoParkkola/trvl/pull/656),
  [#655](https://github.com/MikkoParkkola/trvl/pull/655))

### Security

- `golang.org/x/net` 0.59.0, with the existing http2 exemption recorded.
  ([#663](https://github.com/MikkoParkkola/trvl/pull/663))
- Dependency refresh: `golang.org/x/sync` 0.23.0, `golang.org/x/term` 0.46.0, and `github.com/andybalholm/brotli` 1.2.4.
  ([#660](https://github.com/MikkoParkkola/trvl/pull/660),
  [#659](https://github.com/MikkoParkkola/trvl/pull/659),
  [#662](https://github.com/MikkoParkkola/trvl/pull/662))

## [1.21.6] - 2026-09-10

### Added

- MCP servers publish OAuth Protected Resource Metadata per RFC 9728, so
  clients can discover the authorization server without out-of-band config.
  ([#650](https://github.com/MikkoParkkola/trvl/pull/650))

### Fixed

- Wizz Air API version rotated to 29.15.1. The version sentinel now reads the
  homepage bootstrap config before falling back to its bounded candidate walk,
  which could not reach a new minor at a non-zero patch.
  ([#653](https://github.com/MikkoParkkola/trvl/pull/653))
- `server.json` declares the environment variables each package accepts, so MCP
  clients can prompt for them instead of failing at runtime.
  ([#651](https://github.com/MikkoParkkola/trvl/pull/651))
- Release workflow publishes Docker, npm and the MCP registry after a GitHub
  Release exists, keeps the security gate ahead of dispatch publishes, and
  survives a skipped GoReleaser job.
  ([#637](https://github.com/MikkoParkkola/trvl/pull/637),
  [#638](https://github.com/MikkoParkkola/trvl/pull/638),
  [#639](https://github.com/MikkoParkkola/trvl/pull/639),
  [#640](https://github.com/MikkoParkkola/trvl/pull/640))

### Security

- `google.golang.org/grpc` 1.83.2 (GHSA-2v4p-qf9q-27wj).
  ([#652](https://github.com/MikkoParkkola/trvl/pull/652))
- Dependency refresh: `bogdanfinn/tls-client` 1.16.0, `bogdanfinn/fhttp` 0.6.9,
  `bogdanfinn/utls`, `klauspost/compress` 1.20.0, OpenTelemetry OTLP HTTP trace
  exporter, base image `golang:1.27.1-alpine`, `trufflehog` 3.97.4, and
  `docker/setup-qemu-action` 4.3.0.

## [1.21.5] - 2026-09-04

### Fixed

- Deal search with `--from` no longer aborts the whole query when one RSS
  source is down. Remaining sources still return.
  ([#634](https://github.com/MikkoParkkola/trvl/pull/634))
- Wizz Air client recovers from upstream sentinel-version bumps instead of
  failing closed on a stale version pin.
  ([#619](https://github.com/MikkoParkkola/trvl/pull/619))

### Security

- Go toolchain pinned to 1.26.6 (was 1.26.5) so CI `govulncheck` matches the
  standard-library fixes in that patch, including GO-2026-6218 (`net/url`),
  GO-2026-6088 (`encoding/xml`), GO-2026-5972 (`encoding/asn1`), and
  GO-2026-5026 (`net/http`).
- `google.golang.org/grpc` 1.83.1 (CVE-2026-84304).
  ([#633](https://github.com/MikkoParkkola/trvl/pull/633))
- Indirect `golang.org/x/crypto` 0.56.0 (GO-2026-6354 / GO-2026-6355).

## [1.21.4] - 2026-08-12

### Fixed

- Hotel searches now return completed primary and auxiliary results when the
  shared auxiliary-provider deadline expires instead of waiting for a provider
  that ignores cancellation until the whole request times out. Unfinished
  providers receive explicit timeout statuses, completeness remains partial,
  and collector timeouts count toward each provider's circuit breaker so stuck
  workers are not launched indefinitely. ([#616](https://github.com/MikkoParkkola/trvl/issues/616))
- Configured hotel providers and Booking browser-cookie reads now inherit the
  same request deadline. Already-cancelled cookie lookups do no work and emit no
  misleading timeout warning.

## [1.21.3] - 2026-08-11

### Fixed

- Rental-provider results are now accepted only when the provider's effective
  response URL and page metadata still match the requested destination. The
  shared guard covers HomeToGo, Uniplaces, Wunderflats, Spotahome, Blueground,
  Anyplace, and Landing, including redirects, generic landing pages, sibling
  cities, and lookalike names. HousingAnywhere applies the same fail-closed
  destination rule to its Algolia payload hits. ([#612](https://github.com/MikkoParkkola/trvl/issues/612))
- Flatio fallback results now fail closed when the returned page is for a
  different destination instead of presenting a global or unrelated listing
  pool as local inventory. ([#609](https://github.com/MikkoParkkola/trvl/issues/609))
- Background Nab fetches explicitly disable prompt-capable Keychain access, and
  automated tests isolate ambient Nab binaries, preventing unattended hotel
  searches and the formal test suite from displaying repeated macOS password
  dialogs. ([#611](https://github.com/MikkoParkkola/trvl/issues/611))

## [1.21.2] - 2026-08-10

### Fixed

- `trvl hotels` now rejects stays whose check-in date is in the past before
  contacting providers or writing search results, matching the validation
  already used by the other hotel command paths. ([#606](https://github.com/MikkoParkkola/trvl/issues/606))

## [1.21.1] - 2026-08-10

### Fixed

- Hotel room fallbacks now require a strong property-name match before merging
  OTA inventory, so a nearby hotel that merely shares words such as “hotel” or
  “mare” cannot be attached to the requested property. Booking-readiness signals
  are also scoped to one room or seller instead of being combined into an offer
  that no provider returned. ([#593](https://github.com/MikkoParkkola/trvl/issues/593))
- Hotel, car, and date-window searches now reject date ranges that start in the
  past, consistently with single-date searches. CLI examples use future dates.
  ([#593](https://github.com/MikkoParkkola/trvl/issues/593))

## [1.21.0] - 2026-08-08

### Added

- **`TRVL_NO_BROWSER_COOKIES` — decline browser cookie reads.** Set it to anything but
  `0` or `false` and trvl reads no browser cookie store: neither the in-process reader
  used by hotel and rail search, nor the nab helper used by the rail 403 retry. The
  check sits on the low-level readers rather than the exported wrapper, because
  recovery code reaches them directly and a gate on the public name alone would have
  ignored the user. It also stops the last-resort escape hatch, which opens the user's
  own logged-in browser and then waits for its cookie store to change. Gating only the
  reads left that one failing in the worst direction: the reads returned nothing, but
  the window had already opened, so a user who declined got the browser they refused,
  a wait that could never succeed, and no result at the end of it. Default is
  unchanged. ([#521](https://github.com/MikkoParkkola/trvl/issues/521))

  The two browser opt-outs answer two different questions, and this release makes the
  code match that. `TRVL_NO_BROWSER_COOKIES` answers "may trvl touch my browsers and
  the sessions I am logged into?" — it covers every cookie-store read, the
  `~/.trvl/cookies` cache, and every path that opens the user's own browser — the
  provider escape hatch, and the Trainline and SNCF rail fallbacks that open a window
  when a challenge needs a human. Those two rail paths called the browser opener
  directly and were never gated; an independent review of this release caught it
  before it shipped, so the check now sits on the opener itself, where any future
  caller inherits it, and the message the user sees says the browser is not opening
  rather than announcing one that never appears.
  `TRVL_NO_TIER2_CDP` answers "may trvl run a browser process at all?" — it covers
  every headless browser trvl starts itself. Those browsers attach no user profile, so
  a cookie decline does not stop them; if it did, declining access to your own browser
  would also remove the one acquisition path that still works without it, and hotel
  search would return nothing in exchange for no privacy gained. Known gap: on the
  sites trvl signs into on your behalf, a cookie decline does still switch that
  recovery path off, because the recovered cookies go through the same store that can
  hold cookies copied out of a real browser and that store records no note of which is
  which. Splitting it is tracked as its own change; hotel and rail search keep this
  recovery browser either way. An earlier attempt at
  this release gated the headless paths on the cookie variable and did exactly that. It
  is reverted, both directions are asserted by tests, and a source-level invariant test
  now fails the build if any launch site is ever given a user profile — the claim the
  whole separation rests on.
- `AFKLM_KEYCHAIN_SERVICE` overrides the macOS Keychain service name, so a user who
  files the key under their own name is not forced to adopt trvl's.

### Changed

- **BREAKING — custom provider definitions under `~/.trvl/providers` are no longer
  loaded or executed.** Provider definitions are now reviewed source shipped inside the
  binary; `trvl providers enable <id>` turns one on, and the runtime state file records
  consent, enabled state and health only — it cannot supply endpoints, headers,
  authentication, request templates or response mappings. The `configure_provider` MCP
  tool now returns an error explaining this rather than writing a file.

  **What breaks:** any provider you added before 1.21.0 stops being used. Your files are
  not deleted — they are left in place so you can roll back or migrate them by hand —
  but trvl ignores them and warns once, on first start, that it found them.

  **What to do instead:** if the provider you need is in the shipped catalogue, run
  `trvl providers enable <id>`. If it is not, the route is a reviewed source change: a
  definition under `internal/providers/definitions`, contributed by pull request, or
  carried in your own fork.

  **Why:** a JSON file on disk was executable request-building instruction. Anything able
  to write that directory could direct trvl's HTTP client at a URL of its choosing and
  read the response back — the trust boundary discussed in
  [#538](https://github.com/MikkoParkkola/trvl/issues/538). Narrowing it to reviewed
  source is the difference between "a file decides where we connect" and "a reviewed
  change decides."

- **The price-watch store moved from two JSON files to a single transactional database,
  and price history above your configured limit is deleted on first migration.** The old
  store published watches and history separately, so a crash between the two writes
  could leave them disagreeing
  ([#555](https://github.com/MikkoParkkola/trvl/issues/555)), and every save rewrote the
  whole history — 736 ms at the 95th percentile with 320,000 points, on the scheduler's
  own path ([#575](https://github.com/MikkoParkkola/trvl/issues/575)).

  **What to expect on first run:** trvl backs up both legacy files before touching
  anything, then converts. If you had lowered `TRVL_WATCH_MAX_POINTS_PER_WATCH`, the
  migration now honours it — previously it silently used the compiled-in default of
  1000, so a lowered limit was ignored on migration while applying everywhere else.
  Points above your limit are removed. Run `trvl watch migrate --dry-run` first to see
  the real number; the preview used to under-report it, which is what made this worth
  calling out. ([#585](https://github.com/MikkoParkkola/trvl/issues/585))

  The legacy JSON files are kept. If the conversion is interrupted and leaves a database
  that never finished being written, trvl sets it aside and uses those files instead —
  they were never superseded, so they are still the whole history. That fallback is
  deliberately limited to the unfinished-conversion case: once the conversion completes,
  the legacy files stop being updated and become a frozen pre-migration snapshot, so
  quietly loading them after a later failure would be a rollback rather than a recovery.
  Any other database failure is reported rather than worked around.

- **`TRVL_ALLOW_PRIVATE_PROXY` — reach an HTTP proxy on a private address without
  allowing private destinations.** trvl now honours `HTTP_PROXY`/`HTTPS_PROXY`, checking
  and pinning both the destination and the proxy. A corporate proxy is almost always on
  a private address, and until this variable existed the only way to reach one was
  `TRVL_ALLOW_LOCAL_PROVIDERS=1`, which also unlocks private and link-local
  *destinations* — including the cloud metadata address. Obeying your employer's egress
  policy should not require switching off the guard against server-side request forgery.
  ([#586](https://github.com/MikkoParkkola/trvl/issues/586))

- **The headless cookie harvest now runs by default; `TRVL_NO_TIER2_CDP` turns it
  off.** It was opt-in behind `TRVL_TIER2_CDP`, which meant that for anyone who had
  not read the README, a site answering with a bot challenge produced an empty result
  and no explanation. The path drives an already-installed Chrome, Brave or Edge in
  headless mode — no window, no focus steal, no bundled browser — so the cost of it
  running is a browser process for a few seconds, not an interruption. An explicit
  `TRVL_TIER2_CDP=0` is still honoured: someone who set that meant it. The decline is
  checked at each of the three places in trvl that can start a browser — the two CDP
  drivers in the provider layer and the ground-provider scraper — rather than at the
  entry points above them, so a caller that reaches past those cannot route around it.
- **`TRVL_NO_BROWSER_COOKIES` now also stops the `nab` helper.** The three rail
  providers call `nab` as a fallback once the in-process cookie reader has failed, and
  every one of those calls hands it `--cookies`, so the helper went and read the same
  browser cookie stores the opt-out had just refused to read — the README's "no nab"
  was untrue. The decline is now checked inside the nab client, at the point the helper
  process would be started, so all three call sites are covered at once. The rule for
  reading the variable is written twice rather than shared, because `internal/cookies`
  already imports `internal/nab` and reusing it would close an import cycle; a test in
  `internal/cookies`, the one package that can see both, fails if the two ever disagree.
  The `WithTier2Force` option every rail and hotel caller used to pass is gone: it was
  checked as `!cfg.force && !Tier2Enabled()`, which left the opt-out with no effect on
  any real search. It governs the headless browser only — the visible-window escape
  hatch is a separate path with its own per-provider opt-in and its own confirmation
  prompt.
- **BREAKING — AF-KLM credentials are no longer discovered automatically.** A default
  flight search now reads the `AFKLM_KEY` environment variable and nothing else. It no
  longer consults the macOS Keychain or 1Password, so it starts no subprocess, cannot
  block a search, and cannot surface a credential prompt. If you relied on a Keychain
  entry or a 1Password item, export `AFKLM_KEY` to restore AF-KLM in default searches,
  or run `--provider afklm` explicitly. This matters most for AF-KLM's rail+fly
  itineraries (a train leg from Brussels Midi, Antwerp or Brussels ticketed as part of
  the flight), which no other provider exposes. External credential stores are now
  reachable only under the explicit flag.
  ([#507](https://github.com/MikkoParkkola/trvl/issues/507))
- The 1Password lookup requires a secret reference you supply in `AFKLM_OP_REF`, e.g.
  `op://Private/AF-KLM/credential`. The previously hardcoded reference was a leftover
  from experimental work and named an item only the maintainer had.

### Removed

- **`trvl share --format link` no longer publishes anything.** The option was
  opt-in and never the default: choosing the `link` format created a public GitHub
  gist of the trip card under your own account. On review it caused more trouble
  than it was worth, and the clipboard format already gives you something to
  paste. `trvl share` now prints the card or copies it to your clipboard, and you
  decide who receives it. ([#527](https://github.com/MikkoParkkola/trvl/issues/527))

  If you used `--format link`, the gists it created are still on your account.
  `gh gist list` shows them, `gh gist delete <id>` removes them.

### Known limitations

- **On Windows, a helper that forks something in its first instants can leave that
  child behind.** Every helper is bounded by a deadline on every platform, so none of
  them can hang a search. Cleanup is weaker on Windows: a job object can only be
  assigned to a process that already exists, so a child created in the microseconds
  after the helper starts is not yet a member of the job and survives it. None of the
  programs trvl actually invokes behaves that way, so stray processes are unlikely in
  practice. Closing the window needs a suspended start whose own failure mode leaves
  the helper never running at all, which is worse, so this is documented rather than
  half-fixed. Reasoning in [#526](https://github.com/MikkoParkkola/trvl/issues/526).

### Documentation

- **What trvl reads from your browser is now documented, and it is more than the
  README used to imply.** Hotel and rail sites put bot protection in front of their
  search APIs, and trvl gets past it by reusing your existing browser session, which
  is why searches work without an API key. Three things were undocumented. Starting
  the provider runtime pre-reads your browser cookie stores before any search, because
  the first read goes through the macOS Keychain and costs six to ten seconds cold. A
  Booking.com search looks for its `aws-waf-token` in `~/.trvl/cookies`, then your
  browser's cookies, then a headless harvest through your installed Chrome, writing
  the result back to that cache. A rail search reads cookies for the operator after a
  403. Each cookie is sent back to the operator it came from, as part of the retry that
  needs it, and nothing turns any of this off today. Whether any of it should be opt-in
  is open at [#521](https://github.com/MikkoParkkola/trvl/issues/521).

### Fixed

- **Signing in to a provider could hang forever — and take every later search for
  that provider with it.** When the first attempt at a provider's session failed and
  any of the three recovery routes then *succeeded*, the request never returned. It
  was the success path that hung, so it needed no unusual input; and because the hang
  happened while holding a write lock, every subsequent search for the same provider
  queued behind it and hung too. The recovery routes were reaching for a lock the
  caller was already holding. They no longer take that lock at all: they hand back
  the recovered session values and whichever caller asked for them stores them. Found
  by an independent review of this release; the defect itself predates it, so this is
  a fix to behaviour that shipped earlier, not to anything the release introduced.

- A credential lookup on the default search path could hang forever and accumulate
  stalled helper processes, and could surface an interactive 1Password account-setup
  prompt in the terminal hosting an MCP session. Helper invocations are now bounded,
  detached from the controlling terminal so they cannot prompt, and signalled by
  process group so nothing they spawn is left behind. ([#507](https://github.com/MikkoParkkola/trvl/issues/507))
- A helper that exceeds its deadline now reports that it timed out, instead of
  reporting that no credential is configured.
- Browser-cookie extraction, reached from ordinary hotel and rail searches, had the
  same defect: an unbounded `nab` could stall a search and leave helpers behind. It is
  now bounded, detached, shares one budget across browsers, and stops retrying a
  domain that has just failed.
- A search that skips AF-KLM because `AFKLM_OP_REF` is set but `AFKLM_KEY` is not now
  says so, with a hint naming the fix. Silently dropping a provider the user had
  configured looked like a broken provider.
- **Wizz Air searches work again.** trvl addressed the airline's API by a version
  number that Wizz had retired, and every search against it returned nothing. The
  default now names the version that is live, confirmed against the airline's own
  site rather than guessed. A test refuses any future change that moves it backwards.
  ([#506](https://github.com/MikkoParkkola/trvl/issues/506))

### Security

- **A configured webhook URL is no longer written to the log.** `trvl watch` can post
  price changes to a webhook, and Slack and Discord both carry the shared secret
  inside that URL. When a post failed, the whole URL went into the log at the default
  level — so anyone who attached logs to a bug report handed over a working
  credential. Only the host is logged now. The error text was carrying the URL too,
  which is the half that a smaller fix would have missed.
  ([#536](https://github.com/MikkoParkkola/trvl/issues/536))

  All of the above reported by [@JoshTristram](https://github.com/JoshTristram) in
  [#507](https://github.com/MikkoParkkola/trvl/issues/507), who found around twenty
  stalled `op read` processes under an MCP session, traced them to the default search
  path rather than an explicit provider flag, and spotted the hardcoded vault
  reference that named an item only the maintainer had. He also proposed skipping the
  lookup when `op account list` is empty; the fix taken instead removes the lookup
  from the default path altogether, which covers the signed-out and biometric-locked
  cases that an empty-account check would have missed.
- **A hack sweep now honours the caller's deadline and admits when it is
  partial.** `DetectAll` fans out every hack detector concurrently and waited for
  all of them, so a caller's deadline was advisory: a 1ms deadline took a measured
  1m0.30s to come back. Worse, a truncated sweep was reported as a full one, so an
  agent reading three hacks presented three as the answer when there were more.
  The sweep now returns at the deadline, or at its own bound when the caller set
  none, hands over what arrived, and tells the caller it is partial through both
  the CLI and the MCP tool. A detector cut off by its own per-detector allowance
  counts as incomplete rather than complete, and results already delivered when
  the deadline fires are kept instead of discarded. An empty partial sweep no longer
  reports that none were detected, on either surface, because that claimed a search
  that had finished looking. Neither surface tells you to retry with more time any
  more: the sweep also stops at bounds you do not set, so that advice pointed at a
  knob that does not exist. Nor does either surface guess at a cause any more: an
  incomplete sweep happens for several reasons, including a short deadline of your
  own or a plain cancellation with no deadline at all, so the message says the sweep
  says only that not every detector was confirmed to finish, and diagnoses nothing.
  That wording is deliberate: whether a detector finished a moment before its
  allowance expired is not observable from outside, so the sweep errs toward calling
  itself partial and the message claims no more than the flag supports. It no longer blames a deadline either, which was
  simply untrue when you interrupted a search yourself. And a sweep that did in fact
  finish is no longer reported as partial: cancellation can arrive at the same instant
  as the final result, and the verdict is now computed from what actually arrived
  rather than assumed from the fact that a timer fired. The MCP tool now declares
  `complete` and `note` in its output schema, so an agent reading the schema learns
  about the completeness signal instead of having to know it is there. The same gap
  hid more: six fields on each hack were undeclared, along with the entire AF-KLM
  rail-and-fly bundle, its legs, their costs, and the flag that marks a rail fare as
  an estimate rather than a live quote. All are declared now, so a client can ask for
  the rail-and-fly detail instead of discovering it by accident.
- **A capped readiness verdict now says so instead of implying the property came
  up short.** `trvl prices` could never report "booking ready": the verdict needs
  all four signals true and that endpoint carries no cancellation terms, so
  `refundability_known` was never set. Every property came back "caution", which
  is indistinguishable from a property whose data really is thin. The verdict now
  carries its ceiling and the signals behind it, exposed as
  `booking_readiness_ceiling` and `booking_readiness_ceiling_reasons` in the JSON
  and the MCP schema, and printed below the price table. A signal the source
  cannot supply appears only in the ceiling reasons, never among the ordinary
  downgrade reasons, because listing it there reads as a finding about the offer.
  Based in part on feedback from @RobertoReale.
- **A capped verdict no longer claims every signal was confirmed.** With the
  unobtainable signal moved out of the ordinary reasons, that list is empty on a
  best-case capped source, and the summary fell through to its default: `Booking
  readiness: caution — all signals confirmed`. A verdict that is not ready,
  asserting everything checked out. Capped verdicts now say that every obtainable
  signal was confirmed and name what the source could not supply.

## [1.20.0] - 2026-07-13

### Fixed

- **Cross-currency display honesty across every hack detector.** When you
  searched in a currency other than EUR, several detectors showed a
  EUR-denominated number wearing your currency's label (for example a "£19"
  ferry fare that was really €19). Positioning, open-jaw, flight-combo,
  back-to-back, ferry-positioning, the multimodal routes, rail-competition,
  accommodation-split, departure-tax, error-fare, and night-transport now
  convert every leg into your requested display currency before they compare
  or combine prices. A suggestion whose leg cannot be honestly converted is
  dropped rather than shown with a misleading figure.
- **Estimated ground fares are now labelled as such.** When a ferry or ground
  leg falls back to trvl's built-in fare estimate because no live provider quote
  is available, the ferry-positioning and multimodal routes mark it "(estimated
  fare)" in the description, so a modelled number is no longer indistinguishable
  from a real quote.
- **Wrong cheapest flight in mixed-currency combos.** Flight-combo and
  back-to-back savings picked the numerically smallest raw fare and only then
  converted it, so a fare that merely looked cheaper in a stronger currency
  (90 GBP) could beat a genuinely cheaper one (100 USD). Prices are now
  converted first and the minimum taken in the target currency.
- **Wizz Air self-heal no longer bleeds across hosts.** A discovered API
  version healed against a test or override host is scoped to that host
  instead of overwriting the shared production version, so concurrent
  searches can't force each other's discovered version.
- **Native round-trips retained through truncation** (#472, #473): a
  window-compliant native round-trip is kept when results are trimmed rather
  than displaced by a cheaper non-compliant option.

### Changed

- Hack detectors take their flight and ground searches through a per-call
  `SearchOverride` seam on `SearchOptions`/`DetectorInput` instead of mutable
  package globals (#478), making the offline test suite deterministic and
  race-free.
- `DetectAll` checks the context before dispatching detectors, so a cancelled
  or timed-out request stops instead of leaking live provider calls.

## [1.19.1] - 2026-07-10

### Fixed

- **Hotel search CLI/MCP parity.** The MCP `search_hotels` surface no longer
  seeds a hard nightly-price ceiling from your saved profile (average nightly
  rate × budget flex), which had silently dropped cheaper properties you never
  asked to exclude. Your explicit `BudgetPerNightMax` preference still applies
  on both the CLI and the MCP surface. Adults-only properties are now hidden for
  parties that include children on **both** surfaces (previously the CLI only);
  `search_accommodations` inherits the same rule.
- **Ground transport CLI/MCP parity.** The MCP `search_ground` surface no longer
  seeds a preferred transport mode from your profile, which had silently hidden
  other modes (bus/train/ferry) you never excluded. Both the CLI and the MCP
  surface now show all modes unless you pass an explicit `type` / `--type`.

### Changed

- Internal: extracted the flight and hotel JSON-schema builders into dedicated
  `schema_*.go` files and added regression-test coverage for the cross-provider
  merge/filter/eligibility paths where the truncation bugs above hid. No
  user-facing behaviour change.

## [1.19.0] - 2026-07-01

### Added
- **Italo (NTV) Italian high-speed rail provider.** New default-on, no-key ground
  provider covering Italo's high-speed network (AGV/EVO trains across the
  Milano/Torino/Venezia to Roma/Napoli/Salerno corridors). Uses Italo's modern
  public JSON API (anonymous session token then async availability search),
  returns real fares and schedules, and filters out the Trenitalia-operated
  solutions Italo resells so it never duplicates the dedicated Trenitalia
  provider. Ground provider roster is now 22 (24 transport providers overall).

### Fixed
- **Kiwi flight provider restored after upstream drift.** Kiwi's MCP server went
  stateless (its initialize handshake stopped issuing a session id) and
  redesigned its search response schema; both broke every Kiwi flight search.
  The session id is now treated as optional per spec and the response parser was
  rewritten to the new outbound/inbound-with-segments shape, so Kiwi results
  return again — now with the operating carrier code and flight number per leg.
  The round-trip orchestrator probe was also hardened so a transient throttle on
  one native provider can no longer mask a real regression on another.

## [1.18.0] - 2026-06-28

### Added
- **Return-ticket flight search.** Flight queries now ask Google for native
  round-trip fares first and fall back to stitching one-way legs only when no
  round-trip offer exists, so returned itineraries reflect real round-trip
  pricing instead of two separate one-way prices added together.
- **Booking-readiness verdict for hotels.** Each hotel result now carries a
  `ready` / `caution` / `unverified` label derived from its price, link
  stability, room-match confidence, and refundability signals. Results with a
  trustworthy, bookable price lead the list.
- **Trip landed cost.** Trip plans now include airport transfers and city tax
  in the total, with a clear message when a plan runs over budget.
- **Per-package trip enrichment.** Trip packages now attach weather, public
  holidays, and local events, each with a typed status so missing data is
  explicit rather than silent.
- **Anonymous usage heartbeat (opt-out).** trvl sends at most one anonymous
  heartbeat per install per day so the project can gauge active usage and
  platform mix. It carries no IP, hostname, username, search query, or travel
  data, only a project tag, the version, the Go runtime string, and a random
  local install id. It is off in CI, dev builds, and tests, and you can opt out
  with `TRVL_NO_TELEMETRY`, `NO_TELEMETRY`, or `DO_NOT_TRACK`. See the README
  "Privacy & telemetry" section.

## [1.17.7] - 2026-06-28

### Fixed
- **Release pipeline GoReleaser install path.** The tag workflow now installs
  GoReleaser before `cosign` is on `PATH`, then runs `goreleaser build` and
  `goreleaser release` directly. This keeps artifact signing intact while
  avoiding upstream checksum-bundle format drift in the action installer.
- **Homebrew policy hygiene.** The release workflow comments and hygiene guard
  now stay aligned with the Formula-only Homebrew policy.

## [1.17.6] - 2026-06-28

### Changed
- **Release metadata drift guard.** CI now rejects stale `server.json` and
  `npm/package.json` release metadata when `CHANGELOG.md` documents a newer
  published release.
- **Release pipeline diagnostics.** Docker publishing now has an explicit
  timeout, plain build progress logs, and a hygiene guard that keeps the
  Trivy HIGH/CRITICAL gate ahead of the multi-arch push.
- **Release runtime maintenance.** The tag workflow now uses the reviewed
  Node 24 GoReleaser action pin and the repo consumes the latest setup-go
  action pin from Dependabot.
- **Homebrew macOS policy.** Distribution docs now lock trvl to Formula-only
  Homebrew publishing until Developer ID notarization and a quarantined macOS
  launch check are proven in release CI.
- **Dependency maintenance.** Bumped `github.com/cloudflare/circl` to 1.6.4.

## [1.17.5] - 2026-06-28

### Changed
- **Go-first repo hardening.** Replaced the remaining tracked Python ground-provider scraper with the native Go CDP path, and added CI enforcement that rejects tracked Python files unless explicitly allowlisted.
- **Workflow supply-chain gates.** SHA-pinned workflow runtime actions, moved workflow Node jobs to Node 24, pinned GitNexus CLI usage, and added a workflow-hygiene guard so these constraints stay enforced.
- **Go quality gates and release docs.** Added pinned `golangci-lint v2.12.2` to CI, made `make lint` fail closed when lint/security tools are missing, completed v1.17 changelog compare links, and codified `CHANGELOG.md` as the single justified 800-line exception.

## [1.17.4] - 2026-06-27

### Changed
- **MCP HTTP auth is explicit-only.** `trvl mcp --http` now refuses before binding unless the operator configures a static token, scoped read/write tokens, or OAuth introspection. This removes the hidden generated-token startup path that protected the server but left clients without a usable token; CLI help and remote MCP docs now describe the explicit-auth contract.

## [1.17.3] - 2026-06-27

### Security
- **Generated MCP HTTP token logs redacted.** The short-lived generated bearer token path no longer printed token material in startup logs. This release was superseded by 1.17.4's explicit-auth-only HTTP startup requirement.

## [1.17.2] - 2026-06-27

### Fixed
- **SerpAPI hotel-room fallback logging.** Quieted room fallback debug output so provider fallback diagnostics do not pollute normal CLI/MCP output.
- **GitNexus CI index freshness.** Rebuilt the GitNexus index after a stale-cache CI failure so code-intelligence gates run against current repository state.

## [1.17.1] - 2026-06-27

### Fixed
- **Landing live-test reliability.** Converted the Landing provider live integration into an honest resurrection probe for the current anti-bot 403 behavior instead of reporting a stale provider expectation as a product regression.

## [1.17.0] - 2026-06-27

Provider reliability, verified hotel pricing, circuit breakers, trip-budget honesty, and travelgraph release.

### Added
- **Rail+fly virtual-origin expansion and priced bundles (MIK-3079).** `--rail-fly` now recognises the airport-style virtual origins ANR (Antwerp) and BRU (Brussels) alongside the ZYR rail station, each resolving to the right KL(→AMS)/AF(→CDG) Air&Rail station. A new bundle composer (`internal/hacks/rail_fly_bundle.go`) prices the rail leg + flight leg + return as a **single total** — the rail leg priced via `internal/ground` with a deterministic `groundCostBetween` fallback, so the saving stays one honest number with no live call required. The bundle output carries both legs with timing, a recommended change window, and a connection-guarantee status (airline-protected Air&Rail for a hub origin, self-transfer for an alias origin). An open-jaw rail-return path composes a hack whose outbound is a flight and whose return is a rail leg (fly into one city, train out of another). All new tests are offline and deterministic.
- **Trip composition from confirmation emails (MIK-3088).** A new `internal/inboxparser` package parses raw RFC-822 confirmation emails from KLM, Booking.com, and Airbnb into structured trip artifacts (provider, reference, and trip legs), with unrecognised mail rejected cleanly. `IngestConfirmations` wires parsed records into a trip via `trips.MergeReservationArtifacts`, populating both `Trip.Legs` and `Trip.Bookings` with no manual entry. A new `internal/daygraph` package composes one `DayPlan` per trip day from point-of-interest places, with a deterministic haversine-based route-time estimate; places missing coordinates are surfaced as day warnings rather than dropped. The iCalendar exporter now emits an all-day event per day plan alongside the existing per-leg events.
- **Authorized stealth mode.** Flight and hotel searches gained opt-in `--stealth` support guarded by an authorized-domain allowlist, plus DataDome challenge detection evidence for provider research.
- **Provider inventory.** Added or wired opt-in Vueling, Norwegian Air, AF/KLM, Expedia, Agoda room drill-down, and Google room-level hotel pricing paths; flight CLI `--provider` can select Vueling and Norwegian explicitly.
- **Travelgraph, loyalty, and awards.** Personal travelgraph nudges are available through MCP, nudges consume saved preferences, hack detection is loyalty-aware, detector count is reconciled to 36, and award search can seed from the saved loyalty profile.
- **MCP surface improvements.** Added airline filtering for `search_flights`, one-way trip support in `plan_trip`, carry-on-only baggage filtering, visa country listing, multi-program points arbitrage, global deals with optional origins/currency conversion, and watch-price webhooks/date ranges/alert-drop modes.
- **Ground and provider resilience.** Ground search carries round-trip data and partial-failure status; Distribusion, Norwegian, Rome2Rio, Trainline, Trivago, Skiplagged, Kiwi, and Ryanair now classify or retry provider rate limits more honestly.
- **Shared circuit breakers.** Added an in-memory circuit-breaker primitive and wired it through hotel, flight, and ground provider fan-outs.

### Changed
- **Verified hotel pricing leads.** Real room-level prices are enabled by default in CLI and MCP hotel flows, provider rows with verified room prices rank ahead of lead-in prices, and sort modes keep priced listings ahead of unpriced teasers.
- **Trip plan totals are more honest.** Headline trip plans now show hotel and flight provider coverage, expose hotel price source, prefer native single-ticket round trips, include unavoidable baggage fees, and fold estimated daily spend into `GrandTotal`.
- **Smart-router positioning.** Public docs lead with the compact smart-router value and demote compatibility alias count to back-compat detail.

### Fixed
- **Provider errors stay typed.** Google Flights zero-parse responses, Google Hotels parse failures, Booking.com Apollo parse failures, Kiwi all-dropped decodes, Rome2Rio zero-route responses, bot-wall blocks, 5xx responses, and retryable room provider blocks now surface as typed provider statuses instead of false empty results.
- **Flight ranking and profile filters.** Price-less round-trip fares rank below real-priced results, Kiwi round-trip return legs are preserved, and CLI flight search applies traveller profile budget and time-window filters.

## [1.14.1] - 2026-06-20

### Changed
- **`/dashboard` is now browser-native on localhost.** A loopback bind serves the dashboard without a bearer token (read-only, secret-redacted, local-only — the same posture as `/health`), so `trvl mcp --http` then opening <http://127.0.0.1:8080/dashboard> just works. Non-loopback binds (`--host 0.0.0.0`) still require the token.

## [1.14.0] - 2026-06-20

Operational visibility release.

### Added
- **`trvl status`** — a holistic operational snapshot of every data provider that has been called: success rate, average latency, freshness, circuit-breaker state, and rate-limit pressure, aggregated from the local health log (`~/.trvl/health.jsonl`). Table by default, `--format json` for tooling. Reads only local files — no network, no credentials.
- **`/dashboard` HTTP route** — the same view as a read-only, dependency-free, auto-refreshing HTML page on the MCP HTTP server (`trvl mcp --http`). Auth-gated when a bearer token is configured; an unauthenticated server is loopback-only by design, so the dashboard is safe to open locally.

### Fixed
- **Flight price grid** — a parseable Google response with zero priced cells (common for wide departure×return windows) no longer surfaces the bogus `%!w(<nil>)` string; it now returns a clear "no priced grid cells … try a narrower date range" message.

## [1.10.0] - 2026-06-14

Trust & Discoverability release. The gaps surfaced by @RobertoReale's "Budget Travel Pipeline" blog series, made native.

### Added
- **Flexible-duration date search on the CLI** — `trvl dates` now accepts `--min-duration`/`--max-duration` for a window of stay lengths (e.g. 5 to 7 nights), ranked by price. `--duration N` stays the single-length shorthand. The `find_trip_window` MCP tool already supported this; the CLI now matches.
- **Durable booking fallback** — every hotel price result carries `booking_fallback_url`, a Booking.com property+date deep-link that never 404s, alongside provider links that may expire.
- **Link-durability triage** — provider links are tagged `link_durability` (`stable` for direct OTA links, `expiring` for Google `aclk` ad-click redirects). Dead vacation-rental `travel/clk` redirects are stripped.
- **Tourist-tax note** — accommodation results carry `tourist_tax_note`, a descriptive (never estimated) caveat that a local tourist/city tax may be payable in cash and is in no online total. It never affects ranking.
- **Tax-added-at-checkout flag** — a provider whose shown total equals its pre-tax figure carries `tax_added_at_checkout`, signalling the price will grow at checkout.

### Documentation
- `AGENTS.md` now documents `find_trip_window`, multi-passenger pricing, and a one-binary budget-pipeline recipe, so the capabilities are discoverable.
- README "Available on" section with verified MCP registry listings and independent coverage.

### Credit
- Fixes and roadmap shaped by @RobertoReale's independent testing and his `travel-search` reference implementation.

## [1.9.2] - 2026-06-14

### Fixed
- **Wrong-hotel price guard** — when SerpAPI is configured and a hotel is looked up by name (no Google place ID), the price/room fallback no longer returns the first priced property in the area and labels it verified. It now matches the requested property name and returns no result (`providers: null`) when nothing matches, instead of presenting a different hotel's prices as booking-ready. Reported by @RobertoReale, who hit `Hotel Villa Maria` resolving to `Miramare Sea Resort & Spa`.
- **Homebrew formula freshness** — the public tap now syncs the documented `brew install MikkoParkkola/tap/trvl` formula from trvl releases so it cannot lag behind the cask unnoticed.

## [1.9.1] - 2026-06-13

### Fixed
- **Google Hotels selected-property OTA matrix** — `hotel_prices` now uses SerpAPI efficiently when available: one list lookup to find the exact `property_token`, then one selected-property detail lookup for that hotel. This exposes provider rows with nightly/total prices, booking URLs, and price trust metadata instead of collapsing an unverified list total into a single `Google Hotels` provider.
- **Hotel price fallback safety** — city-level search fallback no longer name-matches a broad location like `Ischia` to an unrelated hotel price when the requested hotel ID is absent. It only uses search-page lead-in fallback after an exact ID match or a property-name-like hint.

## [1.9.0] - 2026-06-13

### Added
- **Criteria-first accommodation search** — added `search_accommodations` as the traveller-facing stay decision surface. It starts from the requested room/apartment need, verifies room-level offers for shortlisted properties, and keeps property lead-in prices out of final ranked offers unless the room/apartment satisfies the requested criteria.
- **Accommodation evidence envelope** — responses now expose criteria echoes, matched/rejected offers, candidate lead-in prices, provider statuses, price basis/confidence, checked timestamps, parser versions, and booking-order hints for refundability-sensitive trips.
- **MCP Apps accommodation views** — added app resources for room/accommodation results so MCP clients can render richer stay options instead of forcing users through plain text.

### Changed
- **Hotel trust model documented across public surfaces** — README, npm docs, plugin docs, bundled skills, `AGENTS.md`, and `llms.txt` now instruct agents to use `search_accommodations` for final stay recommendations and treat raw `search_hotels` prices as lead-in discovery prices.
- **Booking.com reliability** — Booking.com now reuses browser cookies through the shared provider cookie helper, exposes provider reset commands, and prefers a later successful provider status over an earlier fallback failure when multiple Booking paths run in the same search.
- **Release pipeline compatibility** — migrated Homebrew publishing from deprecated GoReleaser `brews` to `homebrew_casks`, removed redundant deprecated GoReleaser Docker stanzas, and kept Docker publishing in the scanned multi-arch release workflow.

### Fixed
- Final accommodation ranking no longer presents unverifiable teaser rates as booking-ready prices for criteria-specific room/apartment requests.
- No-key live accommodation probes no longer emit a false Booking.com failure warning when configured Booking.com provider results succeeded.

## [1.6.0] - 2026-06-04

### Added
- **Door-to-door transfer planning** — closes the first/last-mile gap (the part travellers Google every trip). New capabilities, all reachable via the `travel` smart router:
  - **Transfer comparison card** — `search_airport_transfers` now returns every mode (public transit, airport express, metro, taxi, private transfer, ride-hail) as a choosable option with time, price, pros/cons, and **grounded step-by-step instructions**, plus cheapest / fastest / best-value / most-luggage-friendly labels. No single "best" is imposed; the traveller decides.
  - **Leave-By Scheduler** (`plan_journey` intent) — answers "when do I leave home to reach the gate comfortably, not last-minute?" by backward induction from the flight: airport check-in/security buffer + ground time + mode variance + walk + safety margin, with surfaced assumptions, a confidence band, and a fallback. Conservative by design — never optimistic.
  - **Home→airport auto-stitch** — pass `origin` to `plan_journey` and it computes the home→airport leg itself (comparison card + schedule) instead of requiring the ground option by hand.
  - **Calendar handoff** — `plan_journey` with `as_ics` returns an iCalendar `.ics` carrying a "Leave home" event with a reminder alarm; drop it straight into Apple Calendar, Google Calendar, or Outlook.
  - **Proactive surfacing** — after a flight search, trvl now offers the airport transfer and the leave-by schedule automatically.
  - **Ride-hail options** — Uber and Bolt as deep-links in the card (no API, no scraping, no key); the app shows the real price before you confirm.
  - **Curated airport knowledge base** — 31 major global hubs with conservative, grounded check-in/security buffers so the scheduler uses airport-specific guidance instead of a generic default.
- **Time + location awareness by default** (CLI + MCP) — flight search resolves a missing origin from your saved home airport, then best-effort from your current location; results carry booking-time context. Includes an update-checker fix.

### Changed
- **Token efficiency front-and-centre** — the smart `travel` router advertises **1 tool (~378 tokens) instead of 64 (~33,500 tokens)** in `tools/list`, a measured **98.9% smaller context footprint**. README/npm now lead with this; corrected tool-count drift across all surfaces and added a registry-derived guard so the counts can't silently drift again.
- **Go toolchain pinned to 1.26.4** (was 1.26.3) — picks up the upstream standard-library fixes for GO-2026-5037 (crypto/x509) and GO-2026-5039 (net/textproto).
- Commercial-license sponsor rail added to the README.

### CI / Release
- npm package now published via **Trusted Publishing (OIDC)**, dropping the stored token; opt-in npm-publish job wired into the release workflow.

## [1.5.0] - 2026-05-26

### Added
- **Wizz Air flight provider** — public unauthenticated `be.wizzair.com` timetable endpoint (no key); recovers another ultra-LCC that Google/GDS omit, mapped into the aggregated flight search.
- **Transavia flight provider (opt-in)** — official public API, env-gated via `TRANSAVIA_API_KEY` (AFKLM-style opt-in); no-op when unset.
- **HomeToGo hotel provider** — public SSR+JSON vacation-rental aggregator (no key/browser/proxy); brings whole-apartment inventory alongside the existing 5 hotel sources.
- **Travelpayouts/Aviasales price signals (opt-in)** — `trvl pricetrends ORIGIN DEST`, env-gated via `TRAVELPAYOUTS_TOKEN`; indicative cached fares, deliberately kept out of the bookable merge. Disabled by default.
- **Air quality** — `trvl air CITY` via Open-Meteo Air Quality (European AQI + pollutants), free, no key.
- **Sun times** — `trvl sun CITY` via sunrise-sunset.org (sunrise/sunset/twilight), free, no key.
- **Bike-share** — `trvl bikes CITY` via CityBikes (nearest network + live station availability), free, no key.
- **Full per-leg flight detail in CLI tables** — aircraft type, layover-annotated route, human dates with overnight (`+1`) markers.
- **Direct booking links** beneath flight and hotel result tables (numbered to a `#` column); hotels also link photos.
- **Adults-only hotel filter** — `--children` auto-excludes adults-only properties for parties with children.

### Changed
- Hotel search surfaces degraded/failed providers in CLI output; Booking.com now fails loudly with an actionable cookie fix-hint instead of silently.

## [1.3.0] - 2026-05-25

### Added
- **Nested/overlapping round-trip optimizer (MIK-3076)** — `optimize_nested_rt` MCP tool and `trvl nested` CLI find whether overlapping round-trips beat two separate returns for two visits between the same cities; both windows priced live in parallel. `optimize_booking` routes here when `multi_visit=true`.
- **Direct Ryanair provider (MIK-4963)** — recovers the ultra-LCC Google/GDS omit, via Fare Finder (no API key); carrier/flight number, exact times+price, bag-aware comparable cost.
- **Comparable all-in flight ranking (MIK-4962)** — rank by base fare + unavoidable bag fees − per-user frequent-flyer benefits, FX-normalized; LCC base fares no longer outrank bag-included fares.
- **Evidence envelope (MIK-4950)** — richer per-provider status + completeness; a provider timeout never renders as "no flights found".
- **Multisource resolver for flights & ground (MIK-4951)** — collapses the same itinerary across providers into one result with `cheapest_source`.
- **Price freshness + source-quality registry (MIK-4952)** — stale prices are never labeled "cheapest".
- **Kiwi advanced search (MIK-4956 Phase A)** — round-trip + flexible-date (±0–3 days) pass-through.
- **Canonicalizers (MIK-4949)** — shared ParseMoney/ParseTemporal/ParseDuration/ParsePlace/FormatProviderDate in internal/models.
- **MIK-3087 hotel arbitrage engine** — `internal/hotelarb` now tracks active hotel holds in `~/.trvl/active_holds.json`, evaluates manual re-book decisions against fresh quotes, detects sub-48h last-minute hotel drops at 25%+ below last seen price, and compares hotel points offers against cash using conservative loyalty-program floor values.
- **Hotel re-book CLI flow** — `trvl prices hold` saves a refundable reservation and `trvl prices rebook` fetches current provider prices (or accepts `--current-price`) to present a hold-current vs. manual re-book recommendation.
- **Last-minute hotel watch mode** — `trvl watch add --type hotel --last-minute` and MCP `watch_price(last_minute=true)` surface sub-48h hotel drops through the existing watch notifier/webhook path.
- **Hotel points arbitrage offers** — `trvl points-value --offer program:points[:cash_fees]` compares multiple hotel redemption options in one command; Wyndham Rewards was added to the hotel loyalty program table.

### Added
- **`trvl flights --rail-fly` (MIK-3079)** — opt-in expansion that surfaces KL/AF Air&Rail bundles from rail-connected origins (e.g. BRU/ANR/ZYR for AMS departures), even outside the default hub list.

### Fixed
- **Rail+Fly arbitrage gate (MIK-3079)** — the flight CLI gated rail+fly on the destination airport instead of the origin hub, so departures from a hub (e.g. AMS) never triggered it. Now keyed on origin; the detector fires for the routes it was built for.

### Changed
- **MCP tool annotations complete (MIK-2984)** — every advertised tool carries a ToolAnnotations block (behavior hints + title); coverage test (mcp/tool_annotations_test.go) enforces it.
- Tool surface 63 → 64 compatibility aliases (added optimize_nested_rt); CLI 50 → 51 commands (added nested).

## [1.2.0] - 2026-05-02

### Added
- **`trvl self-update` CLI command** — user-initiated update of the running trvl binary with full cryptographic verification before any swap. Behavior branches by install method (auto-detected from the binary's path):
  - **Homebrew / `go install` / npm**: print the channel-correct upgrade hint (`brew upgrade trvl` / `go install ...@latest` / `npm install -g trvl-mcp@latest`) and exit. trvl REFUSES to overwrite a binary tracked by an external package manager's manifest.
  - **Standalone tarball**: download the latest GH release archive + checksums.txt + `.mldsa65.sig`, verify SHA-256 against the published checksums, verify ML-DSA-65 (NIST FIPS 204 post-quantum) signature against the trust anchor embedded at compile time (fingerprint `05281eded06cc2ab`), extract the binary, atomically replace the running file. Any verification failure aborts and leaves the on-disk binary untouched.
  - **dev build**: no-op.
  - **unclassified**: refuse unless `--force-standalone` is passed.
  Flags: `--check` (non-destructive lookup), `--version=X` (pin target), `--force-standalone` (override unclassified). The trust-anchor fingerprint is printed before any swap so users can spot-check it matches the published value.
- **Install-method detector** (`internal/selfupdate/install_method.go`) — classifies the running trvl binary as one of `{dev, brew, go, npm, standalone, unclassified}` based on path heuristics (Homebrew Cellar layout, `$GOBIN`/`$GOPATH/bin`, `node_modules/trvl-mcp/bin/`, system temp). Read-only — no subprocesses, no network. `SupportsInPlaceReplace()` returns true only for Standalone; `UpgradeHint()` returns the channel-correct one-liner.
- **`provider_health` MCP tool now reports `install_method` + `upgrade_hint`** — when an update is available, the structured output includes the user's install channel and the exact command they should run to upgrade. AI assistants can now give the *correct* upgrade gesture per user instead of a one-size-fits-all hint.

### Internal
- New verifier helpers: `verifySHA256`, `readExpectedChecksum` (goreleaser + BSD-style `sha256sum` formats), `sha256File`, `verifyMLDSAFile`, `extractBinaryFromTarGz` (rejects `..` traversal + absolute paths + symlinks), `atomicReplace` (Unix `rename(2)` -> Windows `.old` shuffle -> cross-FS copy fallback).
- Subcommand-count gate bumped 56 -> 57.
- Cosign keyless verification is intentionally NOT yet performed in the self-update path — ML-DSA-65 alone provides full cryptographic guarantee against silent tampering. Cosign verification via sigstore-go will land in a follow-up for defense-in-depth.

## [1.1.4] - 2026-05-02

### Fixed
- **Race condition in `selfupdate.CheckInBackground`** — `internal/selfupdate/notify.go` previously spawned a goroutine that read the cache, recomputed `UpdateAvailable`, and called `NotifyAvailable`, but `cmd/trvl/main.go` typically exits within milliseconds of `rootCmd.Execute()` returning. The goroutine was killed before it could write the notice to stderr in the common path, so the v1.1.3 daily-update notifier was effectively dead in the wild. Split the function: the warm-cache read + `NotifyAvailable` now run synchronously (microseconds, completes before main exits), and only the HTTP refresh (which populates the cache for the *next* invocation) runs in a 6s-bounded goroutine. Net effect: notification latency is "next invocation after the first one that hit a cold/stale cache". v1.1.3 cache files already on disk feed straight into v1.1.4's correct sync-read path, so the fix self-heals without user intervention. Added `semverCmp` wrapper around `upgrade.CompareSemver` to keep notify.go's imports tight.

## [1.1.3] - 2026-05-03

### Added
- **Daily update-check notification** — `cmd/trvl/main.go` now spawns a fire-and-forget goroutine on every CLI invocation that hits the GH releases API once per 24h (cached at `~/.trvl/update-check.json`) and prints a single-line stderr notice on the next invocation when a newer version is available: `trvl: v1.1.3 available (you have v1.1.2). Release notes: <url>`. Skipped automatically for dev builds, CI environments (CI / GITHUB_ACTIONS / GITLAB_CI / CircleCI / Buildkite / Drone / Jenkins / etc), and when `TRVL_DISABLE_UPDATE_CHECK` is set. Bounded to 6s so trvl's exit is never noticeably delayed.
- **`provider_health` MCP tool surfaces update availability** — adds `trvl_update_available: {available, latest_version, current_version, release_url, checked_at}` to the structured output and a one-line append to the human-readable text when an update is available. AI assistants can now mention "trvl v1.1.3 available" alongside provider health without making their own network call.

### Changed
- **goreleaser config: migrate `archives.format` → `archives.formats: [tar.gz]`** to silence the v2 deprecation warning. Pre-empts a future hard breakage when goreleaser drops `format` entirely. No user-facing change.

## [1.1.2] - 2026-05-02

### Added
- **Hybrid quantum-safe release signing** — every release archive now ships with TWO independent signatures: a cosign keyless ECDSA-P256 signature (Sigstore + GitHub OIDC, no persisted key, classical adversary defense) and an ML-DSA-65 signature (NIST FIPS 204, post-quantum lattice-based, embedded trust anchor, future-quantum-cryptanalysis defense). NIST SP 800-208 transition pattern: defense in depth so a single-layer compromise doesn't break the chain. New release assets per archive: `<archive>.cosign.bundle` and `<archive>.mldsa65.sig`. The matching verifier ships in `internal/selfupdate/` for use by the upcoming v1.2.0 auto-update client.
- **`cmd/keygen-mldsa`** — one-time-use keypair generator for the ML-DSA-65 release-signing root of trust. Marshal/unmarshal + sign-verify roundtrip canary catches a corrupt pair before the privkey ever reaches durable storage.
- **`cmd/sign-mldsa`** — signs a release artifact's SHA-256 digest with the long-lived ML-DSA-65 release key (privkey from `$TRVL_MLDSA_PRIVKEY` env, never logged, never written to disk). Self-verifies the produced signature before writing it so a corrupt key in the secret aborts the release rather than producing un-verifiable signatures.
- **`internal/selfupdate/verify_mldsa.go`** — verifier with the trust-anchor pubkey embedded via `go:embed` at compile time (fingerprint `05281eded06cc2ab`). Distinguishes `errSignatureMismatch` (forged binary, abort permanently) from I/O errors (transient, retry next start) so the auto-update path can treat them differently.

### Changed
- **`.goreleaser.yaml`** — added `signs:` block with two entries (cosign-keyless + mldsa65). Local snapshot builds (`goreleaser release --snapshot`) skip signs by default; only tag-driven CI releases run them.
- **`.github/workflows/release.yml`** — installs cosign v2.4.1 via `sigstore/cosign-installer@v3`, exposes `TRVL_MLDSA_PRIVKEY_V1` from the GH Secret, requests `id-token: write` so cosign keyless can request its OIDC token.
- **`go.mod`** — `github.com/cloudflare/circl@v1.6.3` promoted from indirect to direct dependency (FIPS 204 ML-DSA-65 implementation).

## [1.1.1] - 2026-05-02

### Fixed
- **Circuit breaker stuck-open regression** — `internal/providers/runtime.go`'s eligibility loop and circuit-breaker state had drifted: a provider that ever crossed the failure threshold could remain skipped indefinitely because cooldown was timed off the last *success* rather than the last *failure*. Added `LastErrorAt time.Time` to `ProviderConfig` (`registry.MarkError` now stamps it on every failure), and the breaker now reopens for a half-open probe once `now − LastErrorAt ≥ circuitBreakerCooldown`. A freshly-tripped breaker (`LastErrorAt` zero or within cooldown) still skips deterministically — locked by `TestSearchProvider_CircuitBreakerSkips` (cooldown still active) plus a new `TestSearchProvider_CircuitBreakerHalfOpenProbe` (probe path after cooldown).
- **`search_flights` alliance auto-injection** — `mcp/tools_flights.go` was hard-coercing `opts.Alliances = []string{hints.PreferredAlliance}` whenever the caller did not pass an explicit alliance, which silently filtered out every non-alliance carrier (e.g. Ryanair, EasyJet, Wizz on intra-EU routes) and produced spurious zero-result responses. The alliance preference is now treated as a soft hint only (the existing `cabin_class` and `max_price` auto-injection paths are kept — they degrade pricing gracefully rather than excluding results).
- **`search_natural` heuristic NLU coverage gap** — `internal/nlsearch/parser.go` only matched explicit IATA-coded "X to Y" phrasing, so plain "Helsinki to Prague May 14" fell through. Added a three-tier extractor (explicit IATA → city-name resolver via `models.AirportNames` + 41 manual aliases → bare-IATA fallback) plus natural-date patterns for "May 14" and "14 May". New tests: `TestHeuristic_FromToCityNames`, `TestHeuristic_NaturalDate`, `TestHeuristic_FullNaturalQuery`.
- **`hotel_prices` graceful no-providers path** — when no booking partners are configured the tool no longer returns an opaque error string; `internal/hotels/prices.go` detects the no-partners case via `isNoProviderPricesError` and surfaces a structured `Notice` field on `HotelPriceResult` instead so the LLM can suggest `configure_provider`.
- **`list_trips` MCP OutputSchema mismatch** — `mcp/tools_trips.go`'s `handleListTrips` was returning the raw trips slice while the declared OutputSchema expected `{trips, count}`; strict MCP clients (Claude 4.7+) would reject the structuredContent. Now returns the documented shape, locked by `TestHandleListTrips_ReturnsSchemaShape`.
- **`TestValidateDate_Valid` time rot** — hard-coded date `2026-05-01` rolled into the past on 2026-05-02 and started failing in `mcp/validation_helpers_test.go`. Switched to `time.Now().AddDate(0, 1, 0)` so the gate stays valid as time progresses.

### Added
- **Per-provider transparency on `search_flights`** — `FlightSearchResult.ProviderStatuses` now reports each upstream's outcome with `Status: "ok"|"error"|"skipped"|"circuit_broken"`, plus an actionable `FixHint` when a provider was skipped (e.g. "options not supported by Kiwi"). Mirrors the per-provider transparency `search_hotels` already shipped in v1.1.0 — callers can now see which flight providers contributed, which were skipped, and which failed without re-running the search at debug verbosity. `provider_statuses` is now declared in both `flightSearchOutputSchema` and `hotelSearchOutputSchema` so MCP clients can introspect the field.
- **Circuit-broken hotel providers visible to caller** — `internal/providers/runtime.go` now appends `Status: "circuit_broken"` entries (with cooldown-recovery time + `trvl provider reset <id>` `FixHint`) to the returned statuses slice instead of silently dropping them. Locked by `TestSearchHotelsCircuitBreaksNeverSuccessfulProvider` (now expects `len(statuses) == 1`).

### Changed
- **Bundled Claude skill — KLM Air&Rail checked-bag-safe throwaway pattern** — added a dedicated section to `.claude/skills/trvl.md` documenting the only throwaway shape that survives with checked luggage: KLM/AF Air&Rail tickets where the AMS↔Belgian/Dutch rail station leg is a Eurostar/NS train. The bag is tagged AMS-only by KLM (rail operators don't accept through-checked baggage), so the passenger MUST collect at AMS Schiphol arrivals before the rail leg — at which point the bag is in hand and the rail leg becomes optional. Section enumerates KLM rail-destination codes (ZAP Antwerp Centraal, QYG Antwerp Berchem, ZYR Brussels-Midi, QYU Brussels Airport rail, ZWS Rotterdam Centraal, QYM The Hague HS), explains why connection pricing to a "beyond-AMS" rail destination often undercuts the direct PRG→AMS hub-spoke price, notes that Skiplagged/Google Flights do NOT index Air&Rail (search must be on klm.com / airfrance.com with the train icon enabled, or via the AFKLM Offers v3 provider when wired locally), and lists Mikko-specific routing pairs (PRG/KRK/WAW/VIE/BUD → ZAP/ZYR/ZWS, plus HEL → ZAP/ZYR/ZWS for AMS-flat positioning when AMS pricing is high). Risk reminders cover bag-tag verification at the kiosk, rail voucher refundability, and cutoff-time discipline if the rail leg is intentionally used.

### Changed
- **Bundled Claude skill — discount strategy library + multi-hub carrier hubs** — added two operator-facing reference sections to `.claude/skills/trvl.md`: (1) a "Hub-carrier round-trip throwaway" section codifying the high-leverage hack pattern (book RT origin↔third-city via the carrier's hub, fly outbound + return-to-hub, skip final hub→origin leg) with a verified worked example (KLM HEL↔PRG via AMS €413 vs two one-ways €493, saves €80); (2) a multi-hub carrier table (KLM/AF: AMS+CDG+ORY · SAS: CPH+ARN+OSL · LH Group: FRA+MUC+VIE+ZRH+BRU+DUS · BA: LHR+LGW+LCY · Iberia: MAD+BCN · LOT: WAW+KRK · Aegean: ATH+SKG · ITA: FCO+MXP · TAP: LIS+OPO · single-hub: HEL/IST/DXB/AUH/DOH) so agents pass *all* hubs of a carrier-group to `layover_at` in one search; (3) a "Discount strategy library — strictly trvl-actionable" section enumerating every booking-shape, date, multi-modal, anomaly, bag-math, loyalty, and hotel strategy with the exact trvl tool/parameter that executes it, plus an explicit "out of trvl's reach" subsection (status matches, bid-for-upgrade, mistake-fare social monitors, gate upgrades, Eurostar Snap login, off-peak award calendars, married-segment probing, VPN POS browsing) so agents stop promising what trvl cannot search/execute. Composition heuristics codify the standard chain: optimize_booking → detect_travel_hacks → hub-throwaway retry → find_trip_window for calendar-aware dates → status-user filter layering → strategy-ledger conclusion.
- **Bundled Claude skill (`.claude/skills/trvl.md`) refreshed for v1.1.0 surface** — the bundled skill drifted: it advertised 61 tools in the headline but its tool table only documented ~25 of them, omitting `find_trip_window`, `search_awards`, `search_hidden_city`, `watch_opportunities`, `list_opportunity_watches`, the full `search_flights` filter surface (alliances, layover_at, lounge_required, no_early_connection, min_layover_minutes, exclude_basic, less_emissions, carry_on_bags, require_checked_bag, currency, max_price, max_duration, depart_after/before, first_result, provider), the v1.1.0 ProfileMatch (0-100) scoring + `match_weights`/`airport_affinity`/`excluded_destinations` preference fields, the FixHintCode taxonomy on provider statuses, and the Skiplagged default-merge wiring. Skill now groups all 61 tools by category (Flights / Hotels / Ground / Destinations / Hacks / Reference / Profile / Trips / Watches / Providers), documents headline params per tool, surfaces the optimizer's 9 expansion strategies, lists the 37 hack detectors, and codifies the risk gates for hidden-city and throwaway routings.

### Fixed
- **Live-HTTP tests properly gated** — `TestFlightsCmd_HomeOriginResolves`, `TestWeekendCmd_ValidIATANoNetworkV21`, and `TestWatchCheckCmd_EmptyStore_V29` were guarded only by `testing.Short()`, so they ran on Ubuntu CI (which does not pass `-short`) and could hang the cmd/trvl package past 120s when fanning out to live providers. Switched all three to `testutil.RequireLiveIntegration(t)` — the project's canonical opt-in via `TRVL_TEST_LIVE_INTEGRATIONS=1` — matching the pattern used in `internal/hacks/coverage_target_test.go`. (#66)
- **`flights` CLI input validation** — `trvl flights` now validates origin and destination IATA codes (3 uppercase letters, comma-separated multi-airport supported) before dispatching to any provider, matching the pattern already used in `when/grid/multicity/discover/weekend/explore/setup`. Eliminates the ubuntu CI flake where `TestFlightsCmd_InvalidOriginIATA` could pass or fail depending on which provider happened to error first; negative-path tests now return deterministic errors with no network round-trip. (#65)

## [1.1.0] - 2026-04-28

> Note on versioning: this release contains a breaking change (`ValueScore` → `ProfileMatch`, see below) but ships as `1.1.0` rather than `2.0.0`. The 1.0 surface stabilised only on 2026-04-20 (eight days before this release), and `value_score` had been a public field for less than a week of real-world use, so we treat 1.0.x as a pre-stabilisation window rather than a strict-semver public API. Subsequent breaking changes will go through proper deprecation cycles or trigger a `2.0.0` bump.

### Added
- **Skiplagged flight provider** — open MCP server at `mcp.skiplagged.com/mcp` (no API key, no cookies) wired as the third default flight provider alongside Google Flights and Kiwi. `trvl flights AMS HEL 2026-04-29` now returns merged results from all three; `--provider skiplagged` selects it as the sole source. Surfaces hidden-city / virtual-interlining options without manual flag flipping. Eligibility helper short-circuits options the upstream MCP cannot honour (airline / alliance filters, baggage requirements, exclude-basic, less-emissions); client-guard pattern keeps test-injected clients from auto-dispatching Skiplagged (mirrors Kiwi guard). (#62, #63, #64)
- **OpenTelemetry tracing** — opt-in MCP tracing via `TRVL_OTEL_ENDPOINT`, with per-tool spans and queue/inflight attributes (MIK-3089)
- `search_awards` MCP tool: cross-program award scanner with transfer-partner sweet-spot ranking (MIK-3081)
- `trvl awards` CLI command: find cheapest redemption path across FB/Avios/Aeroplan/Virgin/Asia-Miles (MIK-3081)
- **Chaos fault injector** — `internal/chaos` package: `Transport` wraps any `http.RoundTripper` and injects synthetic 429 / 503 / timeout faults per host according to a `Plan` map; `NewDeterministic` variant for deterministic unit tests. Canary tests cover all three fault types, pass-through, probability gating, and circuit-breaker threshold simulation (MIK-3089)
- `search_hidden_city` MCP tool: hidden-city matrix search ranks priced Origin×hub-beyond offers, computes layover risk score, and returns pre-filled booking URLs per carrier (MIK-3078)
- `trvl hidden-city` CLI command: evaluate a hidden-city routing with customisable risk threshold and booking URL (MIK-3078)
- **`OpportunityWatch`** — rolling-window watcher with configurable interval and favourite-destinations resolver; `internal/watch` package wires `OpportunityWatch` type with `Start`/`Stop` lifecycle and delivers scored opportunities to a channel (MIK-3065)

### Breaking Changes
- **`ValueScore` removed** — `DiscoverResult.value_score` (float64, 0-1) is replaced by `ProfileMatch` (int, 0-100) and `MatchBreakdown` (map[string]float64). Consumers of the `value_score` JSON field must migrate to `profile_match`. The score is computed on-demand; no data migration is required. To restore the old behaviour, revert the commit introducing this change.

### Added
- **`ProfileMatch` score** — `DiscoverResult.profile_match` (int 0-100) is a weighted sum across 12 factors: budget_fit, loyalty_earn, time_window_fit, directness, district_match, airport_affinity, early_connection_compliance, status_retention, lounge_at_transit, bucket_list_boost, warsaw_filter (hard exclusion), family_mode_compatibility. Factor weights are user-tunable via `match_weights` in `preferences.json`.
- **Per-factor breakdown** — `DiscoverResult.match_breakdown` (map[string]float64) exposes per-factor scores in [0,1] so users can see exactly why a trip scored 73 instead of 91.
- **`--explain` flag** — `trvl discover --explain` prints an ASCII progress bar table of per-factor scores beneath the main result table.
- **`match_weights` in preferences** — user can override default factor weights; missing keys keep the built-in default.
- **`airport_affinity` in preferences** — maps destination IATA codes to affinity scores in [0,1]; used by the airport_affinity factor.
- **`excluded_destinations` in preferences** — hard-excludes cities or airport codes from all results (warsaw_filter returns 0 for these; ProfileMatch returns 0 for the whole result).
- **`FixHintCode` enum** — typed root-cause classifier (`AKAMAI_BLOCK`, `DNS_FAIL`, `TLS_TIMEOUT`, `COOKIE_EXPIRED`, `RATE_LIMITED`, `RESPONSE_SHAPE_CHANGED`, `PREFLIGHT_FAILED`, `UNCLASSIFIED`) surfaced in MCP search responses (`fix_hint_code` field on `provider_statuses`) and in the `provider_health` aggregate (`last_hint_code`); persisted per-entry in `~/.trvl/health.jsonl` (`hint_code` field)

### Changed
- **Hotel singleflight cache keys** — hotel deduplication keys now include the full `HotelSearchOptions` filter set, with order-insensitive amenity matching, so distinct hotel searches no longer share in-flight results accidentally
- **`providerFixHint`** — now delegates to the new `classifyProviderError` classifier; hint text updated to be more actionable and accurate (back-compatible: the `fix_hint` string field is still populated)

### Fixed
- **MCP handler race safety** — singleflight winners for flights, ground, and hotels are now cloned before caller-specific post-filtering mutates counts, slices, or nested pointers
- **Singleflight timeout isolation** — shared flight, ground, and hotel upstream work now outlives the first caller's timeout, so one canceled request no longer aborts identical concurrent searches for other callers
- **Watch scheduler shutdown** — calling `Stop()` before `Start()` no longer deadlocks; lifecycle state is synchronized and remains idempotent
- **Race regression coverage** — new and expanded tests lock in caller-private result cloning and scheduler lifecycle behavior across the touched packages

## [1.0.7] - 2026-04-24

> Documented retroactively on 2026-04-28 — this release shipped before the changelog discipline caught up with the four-day v1.0.4 → v1.0.7 patch sprint.

### Added
- **AFKLM Flying Blue cash provider** — opt-in via `--provider afklm` (CLI) / `provider: "afklm"` (MCP arg). Air France-KLM Offers API v3 for cash fares on KL/AF metal, with rail-leg origin codes corrected (only ZYR resolves to a `RAILWAY_STATION`) and top-level connection mapping that populates `route`, `carrier`, `times`, and `duration`
- **Hunt orchestrator** — shared CLI/MCP orchestrator with two new MCP tools, restoring CLI ↔ MCP feature parity (#48)
- **Search flights by city** — when origin or destination is a city name (rather than an IATA code), the search now expands to every member airport automatically so deals out of EIN/ANR/TKU/TLL are not missed (#42, **@Alorse**)
- **`--first` flag and `first_result` MCP parameter** — return only the first result with a valid price after sorting; cuts payload size for price-calendar and quick-estimate workflows (#43 → #49, **@Alorse**)
- **`Personal` field and `ListPublic()` on the provider registry** — lets the CLI/MCP enumerate only providers safe to expose without personal credentials
- **Tag-triggered release workflow + adhoc codesign identifier** (#50) — first cut of the automated release pipeline that all subsequent versions ride on

### Fixed
- **Windows CI parity** — `-short` is now applied on the Windows job, platform-specific tests are gated, content-block assertions tolerate network variability, and the remaining live-HTTP tests are skipped/guarded so the windows-latest matrix is no longer permanently red (#41, #45, #46)

## [1.0.6] - 2026-04-20

### Added
- **55th MCP tool** — `export_ics` produces an ICS calendar feed for booked trip legs

### Fixed
- **Tool-count consistency** — `plugin.json`, `demo.tape`, and README now all report 55 tools (the count was previously drifting between surfaces)

## [1.0.5] - 2026-04-20

### Added
- **Background price-watch scheduler** — long-lived watcher that re-runs `check_watches` on a configurable cadence and pushes drops over webhooks
- **npm wrapper** — `npm install -g @mikkoparkkola/trvl` distribution path so non-Go users can install without `go install`
- **Webhook price alerts** — watchers can now POST drop events to a configurable URL in addition to writing to `~/.trvl/watches.jsonl`

### Changed
- **Cache safety** — broader response-cache audit; bumped MCP coverage tests to lock in the new behavior

## [1.0.4] - 2026-04-20

### Changed
- **`ParseDate` deduplication** — collapsed 75 ad-hoc date-parsing call sites into a single helper, hoisted regexes to package-level `var`s, and reduced per-call allocations across the flight, hotel, ground, and trip-window paths. No external behavior change; user-visible effect is lower latency and lower allocation pressure on hot paths.

## [1.0.3] - 2026-04-20

### Added
- **54 MCP tools** — 4 new tools: `watch_price` (price alert with target threshold), `list_watches`, `check_watches` (re-check all watches for drops), `provider_health` (per-provider success rate, latency, errors)
- **Provider health logging** — append-only `~/.trvl/health.jsonl` records every provider API call with timing and status. Auto-rotates at 1MB
- **Singleflight deduplication** — concurrent searches for the same route coalesce into a single API call (flights, hotels, ground)

### Changed
- **Connection pooling** — MaxIdleConns 100, MaxIdleConnsPerHost 10, IdleConnTimeout 90s for better HTTP connection reuse
- **File splits** — `tools_hotels.go` 939→652 LOC, `tools_flights.go` 883→640 LOC
- **Magic number documentation** — all bare numeric constants annotated with "Why N:" reasoning
- **Legal disclaimer** — expanded to cover all providers, states ToS risk explicitly
- **Booking.com cold-start** — cookie timeout 5s→12s, eager pre-warm at NewRuntime init

### Fixed
- **Hotel post-filter** — external provider results (Airbnb, Booking.com) without ratings no longer dropped by MinRating filter
- **Optimizer currency** — pre-priced ground candidates use input currency instead of hardcoded EUR
- **All staticcheck warnings** resolved (7 total)
- **CI coverage threshold** raised from 50% to 75%

## [1.0.0] - 2026-04-20

### Added
- **50 MCP tools** — `search_hotel_by_name` (cross-provider name-based property lookup with fuzzy matching) and `onboard_profile` (5-phase progressive interview for new users)
- **Profile-driven search** — traveller profile (TravelMode, CityIntelligence, BookingStrategy, PreferenceElasticity, DestinationRelationship) now drives search behaviour as soft defaults. Flights use preferred airlines/alliance/cabin from booking history. Hotels use star rating, property type, price ceiling, and city-specific neighbourhood preferences. Ground transport uses preferred mode. Explicit parameters always override
- **LLM-aware onboarding Phase 0** — before asking questions, the LLM states what it already knows/infers about the user and asks to confirm. Confirmed inferences skip redundant questions in later phases
- **Travel personality model** — captures WHY the user makes decisions: travel modes (solo_remote, with_partner, with_kids, weekend_break), city intelligence (per-city knowledge depth, neighbourhoods, restaurants), booking strategies (machine-readable patterns), price elasticity factors, destination relationship graph (why each city matters)
- **Eurostar Snap routing** — 14-day rolling window for Snap fares, 9 validated routes from snap.eurostar.com, Antwerp station support

### Changed
- **Optimizer currency consistency** — pre-priced ground candidates (rail/ferry) now use the input currency instead of hardcoded EUR, enabling correct cross-candidate cost comparison
- **Hotel post-filter** — external provider results (Airbnb, Booking.com, Hostelworld) without Google-scale ratings now pass through the MinRating filter instead of being dropped. Fixes Paris 121→1 survivor regression for multi-provider searches

### Fixed
- **All 7 staticcheck warnings resolved** — nil contexts replaced with context.TODO(), impossible nil checks removed, unused functions deleted
- **Stale branches cleaned** — removed 6 local + 13 remote branches (copilot, dependabot, worktree artifacts). Only main remains

## [0.9.2] - 2026-04-19

### Changed
- **README overhaul** — updated to reflect 36 hack detectors (was 18), 5 hotel providers (was 3), 574 Go files / 74K LOC / 32 packages / 5400+ tests, added Traveller Profile section
- **Coverage push** — hacks 65.6→91.9%, providers 75.5→80.0%, trip 68.6→71.4%, cmd/trvl 63.0→63.7%
- **Traveller Profile** now tracks Eurostar, European Sleeper, FlixBus AMS↔Paris/Prague routes, Club Eurostar and Tallink Club One memberships, Uber+Bolt rides, public holiday tracking for 9 countries

## [0.9.1] - 2026-04-19

### Added
- **Traveller profile system** — learns from booking history via email parsing + LLM sampling. 3 new MCP tools (`build_profile`, `add_booking`, `interview_trip`) and CLI `trvl profile` command. Profile stores FF statuses, booking history (flights/hotels/Airbnb/ground/rides), accommodation preferences, travel hacks used, family composition, seasonal patterns. Pre-search interviews skip questions the profile already answers
- **Optimizer: EUR currency normalization** — adds `Currency` field to SearchOptions, maps to Google Flights `gl=` parameter (30 currency→country mappings). Optimizer forces EUR so flights, rail, and ferry candidates compare in the same currency
- **Back-to-back ticketing: live price comparison** — 4 parallel flight searches compare 2x one-way vs 2x overlapping round-trip. Shows concrete savings with prices and booking URLs. Falls back to advisory on search failure
- **Booking.com cold-start fix** — background cookie warm-up via `WarmBrowserCookies`. Kooky Keychain read runs concurrently with initialization, eliminating 5-10s sequential blocking on first request
- **Hotel name similarity guard** — `nameSimilar()` uses word-level Jaccard similarity (≥0.5 threshold) to prevent geo-proximity merging of unrelated nearby hotels
- Now 48 MCP tools (was 45), 574 Go files, 5400+ tests

### Changed
- **DRY refactoring** — `newProviderLimiter` replaces 18 identical rate limiters in ground/; `launchProvider` replaces 20 identical goroutine blocks; `resolveAndSearch[T]` generic for FlixBus/RegioJet autocomplete; 12 MCP schema builder helpers replace 597 bare map literals; `validateOriginDest`/`validateDate` consolidate repeated validation
- **SharedClient singleton** — `batchexec.SharedClient()` replaces duplicate `sync.Once` in flights/

### Fixed
- **Hotel dedup too aggressive** — `sameHotelCandidate` now requires address match OR proximity (not just either); different addresses → never merge; geo threshold tightened 500m→100m, geo-merge 150m→50m. Paris: 121→1 collapse fixed (now 156→61 post-merge)

## [0.9.0] - 2026-04-19

### Added
- **Optimizer: departure tax avoidance** — when origin is in a high-tax country (NL €26, DE €15, GB €14), automatically expands candidates to nearby zero-tax airports where tax savings exceed ground transport cost
- **Optimizer: rail competition alternatives** — for routes matching competitive rail corridors (MAD→BCN 4 operators from €7, Italy duopoly from €10, PRG→VIE from €9), the optimizer includes pre-priced train options ranked alongside flights
- **Optimizer: ferry cabin as hotel** — overnight ferry routes (HEL→ARN €35 cabin vs €120 hotel) appear as pre-priced candidates that combine transport + accommodation savings
- **Pre-priced candidate pipeline** — ground transport alternatives (rail, ferry) skip flight search and bag fee computation, ranked directly by all-in cost against flight options
- **Error fare detection** — 36th hack detector flags prices below 50% of the route-distance floor as likely error fares (book immediately) and below-floor prices as flash sales; zero API calls, uses haversine distance classification across 5 route tiers
- **New accessor functions**: `DepartureTaxSavings`, `ZeroTaxAlternatives`, `CompetitiveRailRoute`, `OvernightFerryRoute` expose hack data to the optimizer
- Optimizer now has 9 expansion strategies (was 6): baseline, alternative origins, alternative destinations, rail+fly, date flex, hidden city, departure tax, rail competition, ferry cabin
- Now 45 MCP tools, 36 hack detectors

### Fixed
- **Cross-currency savings display** — optimizer no longer shows misleading savings when comparing candidates in different currencies (e.g. EUR ferry vs RUB flight); same-currency candidates sort first, cross-currency options show no savings
- **Hotel cross-currency savings** — ComputeSavings now groups price sources by currency before comparing; prevents nonsensical "Save €17824" when comparing RUB vs EUR sources for the same hotel

## [0.8.1] - 2026-04-19

### Added
- **CLI `trvl optimize`**: unified optimizer command — searches all combinations of origins, destinations, dates, airlines, and transport modes to find the cheapest booking strategy
- **Self-Transfer detector**: 10 LCC hub airports (BGY, STN, BVA, CRL, CIA, BCN, BUD, DUB, LTN, AMS) with minimum connection times
- **Regional Pass Calculator**: 7 European passes (Deutschlandticket, Klimaticket, Swiss Half Fare, OV-chipkaart, ÖBB Vorteilscard, BahnCard 25/50)
- **Optimizer: date flexibility** via CalendarGraph (1 API call for entire ±N day range)
- **Optimizer: hidden city candidates** — searches beyond airline hub destinations for connecting discounts

## [0.8.0] - 2026-04-19

### Added
- **Unified trip optimizer engine** (`optimize_booking`, 45th MCP tool): 4-phase architecture (expand→search→price→rank) that composes all pricing primitives into optimal booking strategies
- **Return rail skip**: KLM train legs safely skippable both directions (user-confirmed)
- **Throwaway ground segment**: book bus/train past destination, exit early (no enforcement)
- **Eurostar return pricing**: return premium often just €5-10 over one-way
- **Cross-border rail arbitrage**: same train cheaper on ÖBB/DB/CD vs SNCF/Trenitalia
- **Ferry cabin as hotel**: overnight ferry cabin replaces hotel night (HEL→ARN €35 vs €120 hotel)
- **EU261 awareness**: €250-600 compensation rights on EU-departing flights
- **Complete pricing fundamentals** documented for airlines, trains, buses, ferries, hotels, Airbnb — the systematic framework for discovering hacks from discount primitives
- **Composite hack patterns** documented (rail+fly + hidden city + return skip stacking)
- Now 45 MCP tools, 43 CLI commands, 34 hack detectors

## [0.7.1] - 2026-04-19

### Added
- **Auto-trigger hacks on flight search**: CLI shows up to 3 hack tips after every `trvl flights` search; MCP `search_flights` includes hacks array in response
- **Miles tracking**: estimates miles earned per flight (Flying Blue revenue-based, Oneworld distance-based), shows balance updates in CLI
- **Miles redemption value**: calculates cents-per-mile, flags good redemption opportunities
- `internal/baggage` test coverage: 0% → 100% (37 tests)

## [0.7.0] - 2026-04-19

### Added
- **Trip viability pre-check**: new `assess_trip` MCP tool — GO/WAIT/NO_GO verdict checking flights, hotels, visa, weather in parallel (44th MCP tool)
- **Flight combination optimizer**: compares round-trip vs split-airline one-ways; nested/overlapping return tickets for multi-trip savings
- **Rail+Fly Fare Zone Arbitrage**: detects when booking via Antwerp (KLM), Cologne (Lufthansa), Brussels (Air France), Basel (Swiss) triggers cheaper fare zones — train included free
- **Fare Breakpoint Routing**: suggests routing via IST/DOH/DXB/MAD/LIS that exploits IATA fare construction zone boundaries
- **Destination Airport Alternatives**: 15 alternative airports across 12 primaries (BGY for Milan, GRO for Barcelona, BVA for Paris, etc.)
- **Fuel Surcharge Avoidance**: flags high-YQ airlines (BA £400+, LH €250+) and suggests zero-YQ alternatives
- **Advance Purchase Window**: classifies routes into 5 types and advises optimal booking timing
- **Group Booking Split**: advises splitting 3+ passenger searches for cheaper fare buckets
- **Alliance baggage system**: full SkyTeam/Oneworld/Star Alliance membership database with per-tier baggage benefit resolution
- **All-in pricing**: CLI "All-in" column and MCP `all_in_cost` field add bag fees and subtract FF benefits for honest LCC vs full-service comparison
- Now 44 MCP tools, 26 hack detectors

## [0.6.11] - 2026-04-19

### Added
- **Cross-provider price savings**: when multiple providers (Google, Booking, Airbnb, etc.) return the same hotel, surfaces the savings opportunity — "Save €55 via Booking" — in CLI table and MCP JSON output
- **Trip date optimizer**: new `optimize_trip_dates` MCP tool finds cheapest departure dates across a date range using a single CalendarGraph API call (43rd MCP tool)

### Changed
- `search_dates` MCP handler switched from legacy per-date search (N API calls) to CalendarGraph (1 call) — ~29x fewer requests for a 30-day range
- Accommodation split hack hotel lookups now use `MaxPages: 1` — ~8x fewer HTTP requests per segment
- `plan_trip` now shares a single HTTP client across its 3 parallel searches for connection reuse

## [0.6.10] - 2026-04-18

### Fixed
- **Root cause of hung queries**: server context was 120s, overriding the 60s tool timeout — every search got 2 minutes before timing out
- Per-provider 30s timeout prevents any single provider from blocking the search
- Hotel pagination properly bails on context cancellation (was silently continuing)
- Browser cookie lookup reduced from 15s to 5s (keychain is <1s when cached)
- Browser escape hatch wait reduced from 15s to 10s
- Panic recovery in MCP tool handlers (converts crash to error)
- Circuit breaker skips providers with 5+ consecutive failures
- Ferryhopper graceful handling of non-JSON MCP responses
- Flight parse failures logged at debug level

## [0.6.9] - 2026-04-18

### Fixed
- Hung query protection: 90-second per-tool timeout prevents indefinitely blocked MCP calls
- Concurrency limiter: max 4 parallel tool executions (prevents rate limit exhaustion when AI agents spawn 8+ simultaneous searches)
- Queued requests timeout gracefully instead of hanging

## [0.6.8] - 2026-04-18

### Changed
- mcp test suite: 175s → 0.7s (250x speedup with `-short`, 2.3x without)
- Ground transport: DI refactor enables httptest coverage for 5 providers
- Test coverage: 59% → 64% (architectural ceiling without full DI rewrite)

### Fixed
- Data race in `SetExternalProviderRuntime` (sync.RWMutex guard)
- TestProvider missing `${num_nights}` computation (Hostelworld probe fix)
- TestProvider missing `${location}` override for URL-based providers (Airbnb)
- staticcheck SA1012 nil context in test

### Added
- 10 live HTTP tests gated behind `testing.Short()` (skip in fast mode)
- `t.Parallel()` on ~423 independent mcp tests
- httptest DI tests for FlixBus, RegioJet, SNCF, Trainline, Eckeroline

## [0.6.7] - 2026-04-18

### Fixed
- TestProvider: compute `${num_nights}` from checkin/checkout (fixes Hostelworld 400 errors via `--probe`)
- TestProvider: apply `${location}` override for URL-based providers (Airbnb slug resolution in probe path)

### Added
- Google Flights live probe test (HEL→BCN, 143 results verified)
- Ground transport live probe test (Helsinki→Tallinn, 54 routes from 5 providers)
- 120+ new test cases: mcp arg parsing, watch notifier, trips monitor, cookies sanitization
- Coverage: 58.7% → 59.1%

## [0.6.6] - 2026-04-18

### Added
- `trvl providers status` command — health classification (healthy/stale/error), relative timestamps, color output
- `trvl providers status --probe` — live test request against each provider
- Airbnb city_lookup with 130 global cities (URL-safe slug resolution)
- Hostelworld global city coverage: 53→103 cities (Asia-Pacific, Americas, Africa, Oceania)
- httptest-based integration tests for providers, ground transport, hack detectors
- Shared httptest helper in `internal/testutil/`

### Changed
- Provider runtime: city_lookup now overrides `${location}` for URL-based providers (Airbnb)
- Provider catalog: updated Hostelworld/Booking/Airbnb auth hints with correct city IDs and rating scales

## [0.6.5] - 2026-04-18

### Fixed
- All hotel ratings normalized to 0-10 scale (Google 0-5 ×2, Hostelworld 0-100 ×0.1, Airbnb 0-5 ×2)
- Booking.com probe: replaced stale CSRF extraction with production browser-cookie config
- Hostelworld probe: corrected Paris city ID (59→14) and field mappings
- Google EU consent page bypass: detect and retry with pre-seeded consent cookies
- Rooms command: search-page fallback now works for raw hotel ID lookups
- macOS Keychain prompt spam during tests: skip kooky lookups in test binaries
- Preferences auto-migration: MinHotelRating ≤5 auto-doubled to 0-10 scale

### Added
- Google Hotels live probe test
- Airbnb description enrichment (PDP fetch from Niobe SSR cache)
- Booking.com global city coverage (130 cities across all continents)
- `rating_scale` in provider catalog skeleton (guides LLM config generation)
- DESIGN.md architecture documentation
- 83 new test files / test functions covering display formatting, provider edge cases

### Changed
- Provider runtime split: runtime.go (993 LOC) + enrichment.go (257) + auth.go (583)
- Provider catalog: updated auth hints for Booking (browser cookies), Airbnb (SSR), Hostelworld (city IDs)
- MCP tool count: 42→43
- Coverage: 50%→58%

## [0.6.1] - 2026-04-16

### Changed
- `trvl upgrade` command for seamless binary updates
- README rewritten with agent-first install as the recommended setup path
- CLI command count corrected from 41 to 39

## [0.3.15] - 2026-04-12

### Added
- `trvl search QUERY` CLI command — natural-language travel search with CLI
  parity for the `search_natural` MCP tool. Parses intent (flight/hotel/route/
  deals), IATA codes, "from X to Y" patterns, ISO dates, and "next weekend"
  relative dates. Dispatches to the appropriate concrete command. Includes
  `--dry-run` and `--json` flags.
- `trvl calendar [trip_id|--last] [--output FILE]` CLI command — exports
  saved trips (or the most recent search) as RFC 5545 iCalendar (.ics) files
  for import into Apple Calendar, Google Calendar, Outlook, etc. Each leg
  becomes a VEVENT; hotels are emitted as multi-day all-day events; confirmed
  legs get STATUS:CONFIRMED.
- `internal/nlsearch` package — shared natural-language query parser used
  by both the CLI `search` command and (in a future cleanup) the MCP
  `search_natural` tool.
- `internal/calendar` package — pure iCalendar writer (no I/O), reusable
  by both the CLI and any future surface that needs .ics export.

### Changed
- Stale CHANGELOG header `0.6.0` → corrected to `0.3.15` (the versioning was
  briefly inconsistent during the 0.5/0.6 sprint; tags have always been the
  source of truth and ship as v0.3.x).
- README, demo.tape, plugin.json, and the subcommand-count test updated for
  the new total of 38 CLI commands (was 36; +2 net after adding search,
  calendar, and removing an undisciplined `currency` command experiment).

### Removed
- An experimental `trvl currency` CLI command that was added earlier the same
  day. Removed before shipping after a CPO/CTO review concluded it had no
  user-job justification, no Kano signal, and demonstrated feature-creep
  drift. The underlying `destinations.ConvertCurrency` and `ConvertToEUR`
  helpers remain — they are used by every other search command for display-
  currency conversion.

## [0.6.0] - 2026-04-05

### Added
- `trvl hacks` command and `detect_travel_hacks` MCP tool: 18-detector parallel engine for flight and ground savings opportunities — throwaway, hidden-city, positioning, split, night-transport, stopover, date-flex, open-jaw, ferry-positioning, multi-stop, currency-arbitrage, calendar-conflict, tuesday-booking, low-cost-carrier, and four multi-modal detectors
- `trvl hacks-accom` command and `detect_accommodation_hacks` MCP tool: hotel split detection across multi-city stays
- `trvl trips` command (7 subcommands) and 5 MCP tools (`list_trips`, `get_trip`, `create_trip`, `add_trip_leg`, `mark_trip_booked`): persistent trip management stored in `~/.trvl/trips.json`
- `trvl prefs` command and `get_preferences` MCP tool: user travel profile (`~/.trvl/preferences.json`) — home airport, seat preference, FF programs, bag rules, family members
- `search_natural` MCP tool: free-text query parsing via keyword heuristic parser; dispatches to `search_flights`, `search_route`, or `search_hotels` based on detected intent
- `hotel_rooms` MCP tool: room-level availability, board type, and cancellation policy
- MCP progress notifications: long-running searches stream `notifications/progress` tokens to the client
- MCP resource subscriptions: price-watch resources send `notifications/resources/updated` on price changes
- Hack deduplication: `DetectAll` removes functionally identical hacks found by multiple detectors (same type + savings ± EUR 5 + destination airport)
- Tallink rate limit increased from 5 req/min to 10 req/min to handle parallel hacks detectors without context-deadline errors

### Fixed
- Stderr noise: "no X station for" and "no X city found for" provider errors demoted from WARN to DEBUG — these are expected when a provider does not serve a route, not operational failures
- Duplicate hacks in output: `multimodal_positioning` and `ferry_positioning` occasionally found the same ground+flight combo independently; deduplication now collapses these

### Changed
- MCP tools expanded from 19 to 29 (added 10 tools across hacks, trips, preferences, natural search, hotel rooms)
- CLI commands expanded from 24 to 29 (added `hacks`, `hacks-accom`, `trips`, `prefs`, plus `rooms`)
- 19/19 packages compile clean; govulncheck clean

## [0.5.0] - 2026-04-05

### Added
- `trvl route` command and `search_route` MCP tool: multi-modal routing engine combining flights, trains, buses and ferries into Pareto-optimal itineraries — 19th MCP tool
- Ferry providers (5 new ground transport providers, total now 16):
  - **Tallink** — live REST API (`book.tallink.com/api/voyage-avails`), real prices from Baltic Sea sailings (Helsinki, Tallinn, Stockholm, Riga, Turku)
  - **Viking Line** — reference schedule (Baltic Sea: Helsinki, Tallinn, Stockholm, Turku, Mariehamn); will be replaced by Distribusion API
  - **Eckerö Line** — live Magento AJAX API (`getdepartures` endpoint), Helsinki ↔ Tallinn (M/S Finlandia)
  - **Stena Line** — reference schedule (North Sea + Baltic: Gothenburg, Kiel, Karlskrona, Gdynia, Travemünde, Liepāja, …); will be replaced by Distribusion API
  - **DFDS** — live date availability API (`travel-search-prod.dfds-pax-web.com`), North Sea + Baltic (Kiel, Amsterdam, Newcastle, Copenhagen, Kapellskär, Paldiski, …)
- Chrome 146 TLS fingerprint (Post-Quantum + ECH) for improved provider compatibility
- 26 European hub cities for route optimization in the routing engine
- Pareto-optimal itinerary filtering (price vs. duration trade-off)

### Changed
- Ground transport expanded from 11 to 16 providers (added 5 ferry providers)
- MCP tools expanded from 18 to 19 (added `search_route`)
- CLI commands expanded from 22 to 24 (added `route`, `ferry`)
- Removed HTML scraping fallbacks from Viking Line and Stena Line (replaced with clean reference schedules pending Distribusion integration)
- Removed HTML scraping fallback from DFDS (availability API + reference schedule sufficient)

## [0.4.0] - 2026-04-04

### Added
- `trvl trip` command and `plan_trip` MCP tool: one-search trip planning (flights + hotels in parallel) — 18th MCP tool
- Renfe Spanish Railways provider (11th ground transport provider): AVE high-speed and regional rail via Playwright browser scraper; fares EUR 36+ (`renfe.go`)
- SNCF curl-based BFF fallback: shells out to macOS `curl` (BoringSSL TLS fingerprint bypasses Datadome) before trying Playwright scraper; tries three known BFF API paths (`sncf.go`)
- VR Finnish Railways provider (10th ground transport provider) via Digitransit GraphQL API; fixed fares EUR 14+ (`digitransit.go`)
- ÖBB Austrian Railways provider via browser automation (Playwright scraper); live Railjet fares EUR 38+ (`oebb.go`, `browser_scraper.go`)
- NS Dutch Railways provider: schedule search via public API with embedded key (`ns.go`)
- Trainline provider: aggregated rail across major European operators (`f92d7bd`)
- Airport transfer search as ground sub-command (`f58bb49`)
- `trvl watch` daemon mode: background polling on a configurable schedule (`7d07e89`)
- `internal/cookies` package: browser cookie auth for CAPTCHA-protected providers (SNCF, Trainline, ÖBB) (`f529104`)
- `ResolveLocationName`: IATA code → human-readable city name in hotels and ground results
- `DetectSourceCurrency`: session-cached currency detection (single API call, reused across renders)
- IATA alias map with 34 airport codes mapped to city names for deal filtering

### Changed
- Ground transport expanded from 7 to 11 providers (added VR Finnish Railways, ÖBB Austrian Railways, NS Dutch Railways, Renfe Spanish Railways)
- MCP tools expanded from 17 to 18 (added `plan_trip`)
- `--currency` flag now available on all 22 CLI commands (dates, explore, grid, ground, deals, weekend, suggest, multi-city — previously flights + hotels only)
- Ground transport deduplication: same provider + time + price collapsed into one row (`7e82ede`)
- Demo GIF rewritten as 4-act narrative: Discover / Plan / Book / Monitor (`85385b7`, `181eab3`)
- `DetectSourceCurrency` result cached per session — eliminates repeated API calls on calendar/grid renders

### Fixed
- Hardcoded EUR removed from entire codebase — API source currency detected and stamped at response layer (`c9b7ab0`, `c40cd02`, `acd3f8a`)
- Grid, explore, and calendar were mislabelling PLN (and other currencies) as EUR (`71c95e2`, `19f9423`, `d875abb`)
- DB trains: endpoint corrected, real prices extracted from `angebote.preise.gesamt.ab` (`b402c4c`)
- Ground date filtering: RegioJet multi-day results now filtered to requested departure date (`38aa83c`)
- Ground train-type recognition: RegioJet vehicleTypes mapping corrected (trains no longer classified as buses)
- Deal city-name filtering: substring + IATA alias match (e.g. "Paris" matches CDG/ORY deals) (`38aa83c`)
- UTF-8 deal title truncation: byte-slice cut replaced with rune-safe truncation

## [0.3.0] - 2026-04-03

### Added
- Ground transport: FlixBus, RegioJet, Eurostar/Snap, Deutsche Bahn, SNCF, Transitous
- Price tracking: `trvl watch` with threshold alerts and history
- Hotel amenity extraction from Google Hotels search data (18 codes + description)
- Hotel detail page amenity enrichment (opt-in, fetches full amenity lists per hotel)
- Hotel amenity filtering (pool, wifi, breakfast, etc.)
- Hotel filters: price range, rating, distance from center, sort by stars/distance
- Restaurant search via Google Maps (MCP tool)
- MCP 2025-11-25 full compliance: ping, completion/complete, logging/setLevel
- Rate limiting on all API clients
- Watch MCP resources: trvl://watches, trvl://watch/{id}
- Travel deals aggregation from 4 RSS feeds (Secret Flying, Fly4Free, Holiday Pirates, The Points Guy)
- Deal alerts shown inline in flight search results
- Multi-airport search: `trvl flights AMS,EIN HEL,TLL` searches all combos in parallel
- Route watches: monitor prices without specific dates (scans next 60 days)
- Smart price advice: error fare detection (30%+ drops), trend warnings
- CLI eye-candy: box-drawing banners, summaries, booking hints
- Display-width-aware table alignment (ANSI colors + emojis)
- CODE_OF_CONDUCT.md (Contributor Covenant 2.1)

### Changed
- Eurostar searches Snap deals first (up to 50% off), falls back to regular fares
- Improved test coverage across all packages (trip 47%→84%, watch 56%→84%, batchexec 66%→74%)
- README restructured: MCP-first, CLI secondary
- 16 MCP tools (was 13), 20 CLI commands (was 14)

### Fixed
- Zero-price routes filtered from ground transport results
- RegioJet currency parameter now passed correctly
- FlixBus city names populated in leg data
- HTTP server timeouts added (DoS prevention)
- Table alignment with ANSI color codes and emoji characters

## [0.2.0] - 2026-04-02

### Added
- **Explore destinations** — discover cheapest flights from any airport (`trvl explore HEL`)
- **CalendarGraph** — visual price grid across departure and return date ranges (`trvl grid`)
- **Destination intelligence** — weather, safety, holidays, currency, and country info from 6 free APIs (`destination_info` tool)
- **Trip cost calculator** — estimate total cost including flights and hotel (`calculate_trip_cost` tool)
- **Multi-city optimizer** — find cheapest routing order for up to 6 cities (`optimize_multi_city` tool)
- **Weekend getaway finder** — cheapest weekend destinations ranked by total cost (`weekend_getaway` tool)
- **Smart date suggestions** — analyze prices around a target date with savings insights (`suggest_dates` tool)
- **Hotel reviews** — guest review summaries and scores (`hotel_reviews` tool)
- **Nearby places** — points of interest from OpenStreetMap (`nearby_places` tool)
- **Travel guide** — local tips and practical info (`travel_guide` tool)
- **Local events** — upcoming events at destination (`local_events` tool)
- MCP structured content with content annotations (`audience`, `priority`)
- MCP elicitation for interactive parameter collection
- MCP output schemas with full JSON Schema validation for all tools
- MCP prompts: `plan-trip`, `find-cheapest-dates`, `compare-hotels`
- MCP resources: airport codes, flight/hotel usage guides, session summary
- Progressive disclosure with follow-up suggestions in every response
- Travel profile support for personalized recommendations
- 4 Claude Code skills: trvl, travel-hacks, travel-agent, travel-agent-compact
- Booking links to Google Flights and Google Hotels in results
- Docker support (`docker run ghcr.io/mikkoparkkola/trvl`)

### Changed
- Expanded from 4 to 13 MCP tools
- Upgraded MCP protocol to v2025-11-25

## [0.1.0] - 2026-03-15

### Added
- **Flight search** — real-time Google Flights data via batchexecute protocol (`search_flights` tool)
- **Date search** — cheapest flight prices across a date range (`search_dates` tool)
- **Hotel search** — Google Hotels with ratings, prices, and amenities (`search_hotels` tool)
- **Hotel prices** — compare prices across booking providers (`hotel_prices` tool)
- Chrome TLS fingerprint via utls for reliable access
- MCP server with stdio transport (4 tools)
- CLI with table and JSON output formats
- Rate limiting with token bucket and exponential backoff
- Single static binary, zero runtime dependencies
- MIT license

[Unreleased]: https://github.com/MikkoParkkola/trvl/compare/v1.37.0...HEAD
[1.37.0]: https://github.com/MikkoParkkola/trvl/compare/v1.36.0...v1.37.0
[1.36.0]: https://github.com/MikkoParkkola/trvl/compare/v1.35.0...v1.36.0
[1.35.0]: https://github.com/MikkoParkkola/trvl/compare/v1.34.0...v1.35.0
[1.34.0]: https://github.com/MikkoParkkola/trvl/compare/v1.33.0...v1.34.0
[1.33.0]: https://github.com/MikkoParkkola/trvl/compare/v1.32.0...v1.33.0
[1.32.0]: https://github.com/MikkoParkkola/trvl/compare/v1.31.0...v1.32.0
[1.31.0]: https://github.com/MikkoParkkola/trvl/compare/v1.30.1...v1.31.0
[1.30.1]: https://github.com/MikkoParkkola/trvl/compare/v1.30.0...v1.30.1
[1.30.0]: https://github.com/MikkoParkkola/trvl/compare/v1.29.1...v1.30.0
[1.29.1]: https://github.com/MikkoParkkola/trvl/compare/v1.29.0...v1.29.1
[1.29.0]: https://github.com/MikkoParkkola/trvl/compare/v1.28.6...v1.29.0
[1.28.6]: https://github.com/MikkoParkkola/trvl/compare/v1.28.5...v1.28.6
[1.28.5]: https://github.com/MikkoParkkola/trvl/compare/v1.28.4...v1.28.5
[1.28.4]: https://github.com/MikkoParkkola/trvl/compare/v1.28.3...v1.28.4
[1.28.3]: https://github.com/MikkoParkkola/trvl/compare/v1.28.2...v1.28.3
[1.28.2]: https://github.com/MikkoParkkola/trvl/compare/v1.28.1...v1.28.2
[1.28.1]: https://github.com/MikkoParkkola/trvl/compare/v1.28.0...v1.28.1
[1.28.0]: https://github.com/MikkoParkkola/trvl/compare/v1.27.0...v1.28.0
[1.27.0]: https://github.com/MikkoParkkola/trvl/compare/v1.26.0...v1.27.0
[1.26.0]: https://github.com/MikkoParkkola/trvl/compare/v1.25.0...v1.26.0
[1.25.0]: https://github.com/MikkoParkkola/trvl/compare/v1.24.0...v1.25.0
[1.24.0]: https://github.com/MikkoParkkola/trvl/compare/v1.23.0...v1.24.0
[1.23.0]: https://github.com/MikkoParkkola/trvl/compare/v1.22.0...v1.23.0
[1.22.0]: https://github.com/MikkoParkkola/trvl/compare/v1.21.6...v1.22.0
[1.21.6]: https://github.com/MikkoParkkola/trvl/compare/v1.21.5...v1.21.6
[1.21.5]: https://github.com/MikkoParkkola/trvl/compare/v1.21.4...v1.21.5
[1.21.4]: https://github.com/MikkoParkkola/trvl/compare/v1.21.3...v1.21.4
[1.21.3]: https://github.com/MikkoParkkola/trvl/compare/v1.21.2...v1.21.3
[1.21.2]: https://github.com/MikkoParkkola/trvl/compare/v1.21.1...v1.21.2
[1.21.1]: https://github.com/MikkoParkkola/trvl/compare/v1.21.0...v1.21.1
[1.21.0]: https://github.com/MikkoParkkola/trvl/compare/v1.20.0...v1.21.0
[1.20.0]: https://github.com/MikkoParkkola/trvl/compare/v1.19.1...v1.20.0
[1.19.1]: https://github.com/MikkoParkkola/trvl/compare/v1.19.0...v1.19.1
[1.19.0]: https://github.com/MikkoParkkola/trvl/compare/v1.18.0...v1.19.0
[1.17.6]: https://github.com/MikkoParkkola/trvl/compare/v1.17.5...v1.17.6
[1.17.5]: https://github.com/MikkoParkkola/trvl/compare/v1.17.4...v1.17.5
[1.17.4]: https://github.com/MikkoParkkola/trvl/compare/v1.17.3...v1.17.4
[1.17.3]: https://github.com/MikkoParkkola/trvl/compare/v1.17.2...v1.17.3
[1.17.2]: https://github.com/MikkoParkkola/trvl/compare/v1.17.1...v1.17.2
[1.17.1]: https://github.com/MikkoParkkola/trvl/compare/v1.17.0...v1.17.1
[1.17.0]: https://github.com/MikkoParkkola/trvl/compare/v1.16.0...v1.17.0
[1.14.1]: https://github.com/MikkoParkkola/trvl/compare/v1.14.0...v1.14.1
[1.14.0]: https://github.com/MikkoParkkola/trvl/compare/v1.13.3...v1.14.0
[1.10.0]: https://github.com/MikkoParkkola/trvl/compare/v1.9.2...v1.10.0
[1.9.2]: https://github.com/MikkoParkkola/trvl/compare/v1.9.1...v1.9.2
[1.9.1]: https://github.com/MikkoParkkola/trvl/compare/v1.9.0...v1.9.1
[1.9.0]: https://github.com/MikkoParkkola/trvl/compare/v1.8.2...v1.9.0
[1.6.0]: https://github.com/MikkoParkkola/trvl/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/MikkoParkkola/trvl/compare/v1.4.1...v1.5.0
[1.3.0]: https://github.com/MikkoParkkola/trvl/compare/v1.2.3...v1.3.0
[1.2.0]: https://github.com/MikkoParkkola/trvl/compare/v1.1.4...v1.2.0
[1.1.4]: https://github.com/MikkoParkkola/trvl/compare/v1.1.3...v1.1.4
[1.1.3]: https://github.com/MikkoParkkola/trvl/compare/v1.1.2...v1.1.3
[1.1.2]: https://github.com/MikkoParkkola/trvl/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/MikkoParkkola/trvl/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/MikkoParkkola/trvl/compare/v1.0.7...v1.1.0
[1.0.7]: https://github.com/MikkoParkkola/trvl/compare/v1.0.6...v1.0.7
[1.0.6]: https://github.com/MikkoParkkola/trvl/compare/v1.0.5...v1.0.6
[1.0.5]: https://github.com/MikkoParkkola/trvl/compare/v1.0.4...v1.0.5
[1.0.4]: https://github.com/MikkoParkkola/trvl/compare/v1.0.3...v1.0.4
[1.0.3]: https://github.com/MikkoParkkola/trvl/compare/v1.0.2...v1.0.3
[1.0.0]: https://github.com/MikkoParkkola/trvl/compare/v0.9.4...v1.0.0
[0.9.2]: https://github.com/MikkoParkkola/trvl/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/MikkoParkkola/trvl/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/MikkoParkkola/trvl/compare/v0.8.3...v0.9.0
[0.8.1]: https://github.com/MikkoParkkola/trvl/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/MikkoParkkola/trvl/compare/v0.7.2...v0.8.0
[0.7.1]: https://github.com/MikkoParkkola/trvl/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/MikkoParkkola/trvl/compare/v0.6.11...v0.7.0
[0.6.11]: https://github.com/MikkoParkkola/trvl/compare/v0.6.10...v0.6.11
[0.6.10]: https://github.com/MikkoParkkola/trvl/compare/v0.6.9...v0.6.10
[0.6.9]: https://github.com/MikkoParkkola/trvl/compare/v0.6.8...v0.6.9
[0.6.8]: https://github.com/MikkoParkkola/trvl/compare/v0.6.7...v0.6.8
[0.6.7]: https://github.com/MikkoParkkola/trvl/compare/v0.6.6...v0.6.7
[0.6.6]: https://github.com/MikkoParkkola/trvl/compare/v0.6.5...v0.6.6
[0.6.5]: https://github.com/MikkoParkkola/trvl/compare/v0.6.4...v0.6.5
[0.6.1]: https://github.com/MikkoParkkola/trvl/compare/v0.6.0...v0.6.1
[0.3.15]: https://github.com/MikkoParkkola/trvl/compare/v0.3.14...v0.3.15
[0.6.0]: https://github.com/MikkoParkkola/trvl/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/MikkoParkkola/trvl/compare/v0.3.15...v0.5.0
[0.4.0]: https://github.com/MikkoParkkola/trvl/commit/6676552
[0.3.0]: https://github.com/MikkoParkkola/trvl/compare/v0.2.1...v0.3.0
[0.2.0]: https://github.com/MikkoParkkola/trvl/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/MikkoParkkola/trvl/releases/tag/v0.1.0
