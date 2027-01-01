# Do two separate flight tickets still save money after bags?

These rules were written, reviewed and committed before the first score was computed. `scripts/joinedflights` computes it:

```bash
go run ./scripts/joinedflights fares.csv folder-with-flight-records
```

The [result](#result) was added afterwards; the rules were not changed.

## Question

A traveller wants to fly from A to B on a day. Is a pair of separate nonstop tickets A to H and H to B cheaper than the best single ticket, after real 2022 bag fees and after what really went wrong?

If not clearly, trvl should not offer such trips as a way to save money.

## Data

- **Fares:** [Expedia fares](https://www.kaggle.com/datasets/dilwong/flightprices), searched from 16 April 2022, 16 US airports. Searches 7, 21 and 45 days ahead are scored. Searches 1 day ahead serve only as late prices.
- **Flights:** [US on-time records](https://transtats.bts.gov) *by selling airline* (this covers regional partners), January to September 2022.
- **Scored departures:** 1 June to 7 September 2022. Trips can then be repaired up to 9 September. Departures from 10 September on are kept unused for a later final test.
- A case is searched A, searched B, departure day and days ahead, with at least one single ticket on offer. Fares of one search day count as bought together; they were collected on the same day, not at the same minute. This is said in the report.

## Costs

Fare + bags + repair, for one adult.

**Travellers:** *small bag only* (no fees); *cabin bag*; *checked bag* (without a full-size cabin bag).

**Bag fees** of summer 2022, per ticket, one way, in dollars:

| Airline | Checked, at booking | Checked, at airport | Cabin, at booking | Cabin, at airport |
| --- | --- | --- | --- | --- |
| American, Delta, Alaska, Hawaiian | 30 | 30 | 0 | 0 |
| United, JetBlue | 30 | 35 | 0; basic fare: as checked | 0; basic fare: United 60, JetBlue 65 |
| Spirit | 37 | 70 | 43 | 71 |
| Frontier | 55 | 79 | 62 | 79 |
| Sun Country | 30 | 50 | 30 | 50 |
| Southwest | 0 | 0 | 0 | 0 |

Sources: the airlines' own archived pages for American, Delta, Alaska and Southwest; archived guides of [Thrifty Traveler](https://web.archive.org/web/20220806001446/https://thriftytraveler.com/guides/airlines/spirit-airlines-baggage-fees/) and [The Points Guy](https://web.archive.org/web/20220903170701/https://thepointsguy.com/guide/airline-baggage-fees/) for the others. Spirit, Frontier and Sun Country change their fees by route and date; theirs are typical examples, not a price list.

A United or JetBlue basic traveller who knows the rule checks the bag. The first airline on a ticket sets the fee, the same for all its flights; basic comes from the fare's own flag. Fares of any other airline are counted and left out for both sides.

Each traveller chooses tickets by fare plus bags, so the best single ticket can differ per traveller. Both sides always use the same fee column.

## Joined trips

Both flights nonstop, same departure day, same airport at H by the code on the ticket, planned change 60 minutes to 12 hours. Times are compared as absolute times; flights are looked up by local date at their own airport.

- **Main rule, which alone decides:** the cheapest pair with a planned change of at least 3 hours, offered if its fare plus bags is lower than the best single ticket's.
- **Second rule, for information (the trial's idea):** fare + bags + expected repair, offered if lower than the single ticket's fare + bags + expected repair. It may use only what was known on the booking day: late arrivals by airline and three-hour block from January to March 2022; cancelled share by airline from the same months; and as late price the median of the cheapest 1-day-ahead fares seen up to the booking day, or twice what the ticket costs if none. An airline or time of day with under 200 flights uses the figure for the airline, then for all. A lost flight is never counted as a gain. Missing the change and losing a flight are priced as separate events: P(first flight gone) + P(second gone) + P(both fly) x P(late).

## What really happened

Each flight on a ticket is looked up by selling airline, both airports, local day and planned departure within 15 minutes.

| State | When | Effect |
| --- | --- | --- |
| Flown | match, not cancelled | real departure and arrival |
| Moved | no match, but the airline flew that route at another time that day | traveller takes the nearest one, free |
| Cancelled | match, cancelled | next flight of that airline on the route that day, free; else gone |
| Gone | the airline flew that route within 7 days, not that day | refund of that ticket, repair |
| Unknown | the airline has no record on that route within 7 days | a gap in the records: main case treats it as flown on time; hard case as gone |

**Change missed** (joined trips only): the first flight's real arrival plus the changing time is later than the second's real departure. Changing time: 45 minutes, or 90 if either ticket has a checked bag (collect it, or hand it in before the desk closes). For the bag desk the *planned* departure counts, since desks do not wait. The second ticket is lost without refund.

**Repair, the same for both kinds of ticket:**

- Where the traveller is: at A if the first flight has not flown, else at H.
- Buys the cheapest 1-day-ahead fare, with its bag fee, from that airport to B, leaving no earlier than the traveller can be ready (cancelled flight's planned time plus 60 minutes, or real arrival plus the changing time). If none that day: the cheapest of the next day plus $150 for the night. If no price is on record: the median of the cheapest 1-day-ahead fare of each day from that airport to B, then from where the trip began to B, then of all.
- Money back: the full fare and bag fee of a ticket whose flight is gone, less an equal share for each flight already flown. Nothing for a ticket the traveller misses.
- A joined trip whose first flight is gone also loses its second ticket, unless the repair still reaches it. It takes the cheaper of: a new A to H fare that reaches the second flight as planned, or a new A to B fare. A second flight that is gone too is paid back.
- On a single ticket, a late first flight costs nothing: the airline rebooks.
- A flight that landed elsewhere and has no arrival on record counts as six hours late.

A 1-day-ahead fare is a stand-in for the price at the airport, which nobody recorded. So the **hard case** doubles all repair prices, gives no free seat after a cancellation, and counts Unknown as gone, on both sides alike.

## Headline and range

- Saving = 1 - (total cost of what the main rule picks) / (total cost of the best single tickets), over all cases, offered or not.
- Costs are added up, so dear trips weigh more; the plain average of each case's saving is shown beside it, and does not decide.
- 95% range: whole departure weeks (Monday to Sunday) drawn again 2,000 times, seed 11743, 2.5th to 97.5th percentile (about 14 weeks, so it is rough). Every week, and the result with each week left out, are listed.
- Also: results by days ahead and by whether the best single ticket is nonstop, share of cases offered, mean saving when offered, share that ended dearer and their mean loss, extra planned hours, results by airline pair.
- Fare plus bags without any repair is shown as a description. It stops nothing.

## Verdict, fixed now

"Holds" for a traveller = the lower end of the range is above 0 for the main rule in all four settings: booking or airport fees, main or hard case.

| Holds for | Verdict |
| --- | --- |
| cabin bag and checked bag | go on |
| any other mix that includes at least one traveller | narrow: only for the travellers where it holds |
| none | stop: not a way to save money |

If main settings hold and only hard ones fail, the report says so in its first line; the verdict stays as in the table.

## Checks on the scoring code, written first

1. A single ticket and a joined trip in the same broken state pay the same.
2. Different airports at H are never joined.
3. A made-up set with known costs gives the known saving, by hand.
4. The single ticket scored against itself gives exactly 0.
5. The second rule's answer does not change when later fares or flights are altered.
6. A departure from 10 September on stops the program.

## Not taken

- Matching flights by the searched airport. Expedia lists Ontario under Los Angeles, Love Field under Dallas/Fort Worth and Trenton under Philadelphia; matched that way, real flights look as if they never existed.
- A learned delay model, seats left, prices for lost hours: not needed for this decision; lost hours are shown.

## Result

**Go on: the saving holds with a cabin bag and with a checked bag, but it is small.** Over all 62,497 cases (1 June to 7 September 2022, 15 weeks) the main rule saves, with the 95% range in brackets:

| Traveller | Bags paid | Main case | Hard case |
| --- | --- | --- | --- |
| Small bag only | no fee | 4.23% (3.88 to 4.63) | 4.06% (3.42 to 4.77) |
| Cabin bag | at booking | 1.64% (1.45 to 1.81) | 1.33% (1.06 to 1.67) |
| Cabin bag | at the airport | 1.18% (1.04 to 1.32) | 0.88% (0.63 to 1.13) |
| Checked bag | at booking | 1.49% (1.34 to 1.65) | 1.33% (1.09 to 1.60) |
| Checked bag | at the airport | 0.82% (0.69 to 0.94) | 0.70% (0.52 to 0.89) |

What a traveller sees when a joined trip is offered (main case, bags paid at booking):

| Traveller | Cases with an offer | Mean saving | Ended dearer | Mean loss then | Extra planned hours |
| --- | --- | --- | --- | --- | --- |
| Small bag only | 15.6% | $47 | 3.3% | $169 | 4.5 |
| Cabin bag | 7.2% | $44 | 3.5% | $180 | 3.7 |
| Checked bag | 6.2% | $50 | 3.7% | $197 | 3.4 |

- **Where it comes from:** mostly trips whose best single ticket already has a change: 6.44%, 2.70% and 2.51% for the three travellers. Where the best single ticket is nonstop: 1.13%, 0.25% and 0.15%.
- **Every week is above zero,** and leaving any one week out hardly moves the figure.
- **Days ahead (7, 21, 45):** 3.88%, 4.49%, 4.42% with a small bag; 1.29%, 1.51%, 1.74% with a checked bag.
- **Plain average per case,** which does not decide: 2.37%, 0.83% and 0.73%.
- **The second rule** saves slightly more (4.51%, 1.73%, 1.54% in the main case, bags paid at booking), but its trips end dearer about two to three times as often, with smaller losses.

### Does pricing the risk beat the plain rule?

Added after the first score and before its own run: the second rule is compared with the main rule case by case, over the same weeks. The gain is clear for a traveller only if the lower end of its range is above 0 in all four settings, the same bar as above. If it is not clear with bags, the plain three-hour rule is enough.

**Not clear with bags: the plain rule is enough.** How much less the second rule's trips cost than the main rule's:

| Traveller | Bags paid | Main case | Hard case |
| --- | --- | --- | --- |
| Small bag only | no fee | 0.19% (0.05 to 0.32) | 1.06% (0.68 to 1.39) |
| Cabin bag | at booking | -0.01% (-0.13 to 0.11) | 1.57% (1.06 to 2.06) |
| Cabin bag | at the airport | -0.05% (-0.14 to 0.04) | 1.56% (1.11 to 1.99) |
| Checked bag | at booking | -0.06% (-0.13 to 0.00) | 0.80% (0.50 to 1.07) |
| Checked bag | at the airport | -0.10% (-0.16 to -0.04) | 0.35% (0.19 to 0.49) |

The gain in the hard case comes mostly from choosing safer *single* tickets, which the second rule also does, not from better joined trips. With a cabin bag paid at booking that is about 1.4 of the 1.57 points.

**Limits:** summer 2022, 16 US airports, same-day pairs of nonstop flights. One-way trips only: the data has no return fares, and a discounted return ticket can be cheaper than two joined one-way trips. The 1-day-ahead fare stands in for the airport price. Fees of Spirit, Frontier and Sun Country are typical examples. The extra hours are not priced. 7,353 fares of airlines without a fee in the table were left out.

**Decision, 1 January 2027:** no prediction of missed changes will be built. The three-hour rule is enough.
