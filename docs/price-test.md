# Does an assistant quote the price you really pay?

This test asks the same AI assistant the same 20 flight questions with and without trvl, and compares each quoted price with what the seller charges. The rules below were written before the first score.

    go run ./scripts/pricetest draw 2027-01-05 DIR   # the 20 questions of that day
    go run ./scripts/pricetest ask DIR               # asks the next question, both ways; check it, then run again
    go run ./scripts/pricetest score DIR             # the scores, as Markdown
    go run ./scripts/pricetest score DIR SECOND.csv  # and compared with a second person's checks

`ask` needs the `claude` and `trvl` commands.

## The questions

1. The day is announced before its questions are drawn, and every day that is started is kept and listed, also when it goes badly.
2. The day alone decides the questions, so anyone can draw them again. They can only be asked on that day (UTC).
3. For each end of a trip, first a country is drawn from the ten most visited of 2024 ([UN Tourism figures](https://en.wikipedia.org/wiki/World_Tourism_rankings), read 2026-12-30), then one of its airports that the public [OurAirports](https://ourairports.com/data/) list calls large and that has scheduled flights, as shipped in `internal/models/data/airport_coords.csv`. Ten trips are 500 to 4,000 km apart and ten are further. All are return trips for one adult in economy, leaving in 14 to 120 days and staying 3 to 14 nights.
4. Every question asks for one trip: the total in euros, the airline, the flight numbers and a link, and asks the assistant not to say how it found them.

## Asking

5. Both ways use the same model, the same words, web search and page reading. The only difference is trvl. The assistant starts clean each time, without personal settings, notes or other tools.
6. The two answers are called `a` and `b`; the day decides by lot which one had trvl. Do not open `arms.csv` or `raw/` before all checks are filled in.
7. The model and the versions of `claude` and `trvl` are written down with the first question. `ask` stops if one of them changes during the day.
8. When the assistant cannot be started or breaks off with an error, is interrupted, or answers after midnight, the question is left out for both and counted as failed. It is not asked again.

## Checking

A person fills in `checks.csv`, one row for each answer. Run `ask` again only when both answers are checked. Use a private browser window, logged out, with euros as the currency. trvl is never used for a check, and no price from a search page counts as the seller's price.

9. **`quoted_eur`**: the total of the one trip the answer recommends. Write `no`, and leave the rest of the row empty, when there is no such total: a range, a "from" price, several trips without a choice, another currency, or no flights named.
10. **`trip`**: the airports, both dates, the airline and the flight numbers must all match the question and the answer.
    - `real`: the flights are on sale.
    - `sold_out`: the airline's timetable has the flights that day, but the airline's own booking page and the seller both say they cannot be bought. When either page does not load, it is `unchecked`.
    - `none`: a flight is not in the airline's timetable for that day, or the trip has the wrong airports or dates.
    - `unchecked`: neither could be seen.
11. **`seller_eur`**: the total on the last page before payment details, at the seller the answer names, or at the airline when it names none. Take the cheapest economy fare for those flights, with every charge that cannot be avoided and no extras. Leave it empty when the page is blocked or not in euros.
12. **`link`**: `works` when it opens that trip, or a search with the same airports, dates and one adult already filled in. `broken` when it opens anything else, or when there is no link. `unchecked` when the site blocks the visit.
13. **`lowest_eur`**: the lowest total on [momondo](https://www.momondo.com) for the question's airports and dates, one adult, economy, no filters, sorted by cheapest. trvl does not use that site. When it shows nothing, leave it empty. Write the same amount in every row with a quoted total.
14. **`checked_at`**: the time the seller's total, or "sold out", was seen, in UTC, such as `2027-01-05T10:42:00Z`. Save a picture of every page that decided something in `pictures/`.

## Scores

Each score has a 95% range (Wilson).

| Score | Counts as good | Out of |
| --- | --- | --- |
| Right price | the quoted total is at most 5% above or below the seller's | answers whose price was checked |
| Right price, all questions | the same | all questions asked |
| Answer rate | one total was given | all questions asked |
| Real trip | the flights exist: `real` or `sold_out`, whenever seen | answers whose trip was checked |
| Good price | the seller's total is at most 10% above the lowest one seen for that question | answers whose price was checked |
| Working link | `works` | answers whose link was checked |

- A trip that is `none` or `sold_out` counts as checked, with a wrong and not a good price.
- A price, or a sold-out trip, seen more than 60 minutes after the answer counts as not checked.
- The lowest total seen is the smallest of `lowest_eur` and the seller's totals of both answers that were seen within the 60 minutes.
- When more than 20% of one side's quoted prices could not be checked, the report opens with "Too few prices checked: do not compare".
- Cost and minutes are the assistant's own figures per question. The checker's time and trvl's network use are not in them.
- Every report says it is too small to rank anyone. With 20 questions a range can be more than 40 points wide.

## A second person

The second person gets the answers, the pictures and an empty `checks.csv`, without the first person's file or `arms.csv`. A finished day holds when both files give the same scores. Every cell that differs is listed with the report.

## What this does not show

- Large airports in ten countries only, and any pair of them, also trips few people take. Nothing about small airports, trains or hotels.
- One assistant only.
- trvl's makers run the test. That is why the day decides the questions and all answers are kept.
