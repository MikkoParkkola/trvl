# When are two room offers the same room?

Two sellers rarely use the same name for a room. This page says when trvl calls two offers the same, and how a program that decides it is scored. The rules err on the side of the guest: joining two rooms that differ is worse than listing one room twice.

## The idea

Compare what each offer **promises** the guest.

- **Same**: both offers promise the same room.
- **Different**: no single room can keep both promises.
- **Not sure**: one room could keep both promises, but the promises are not equal.

Silence promises nothing. "Deluxe King" against "Deluxe King, city view" is therefore *not sure*: the first seller may hand out a courtyard room. When both offers are silent on a fact, that fact does not count.

*Same* also needs something to stand on: both offers must promise the same bed, view or grade. "Room" against "Room" is *not sure*.

## Facts that decide

Mark each fact *same*, *different* or *not sure* by the rule above.

1. **Bed.** King, queen, double and twin (two singles) all differ. "Double or twin" may be either, so against "twin", or against "double or queen", it is *not sure*. A sofa bed or extra bed that is promised counts as a bed; one that can be asked for is a term.
2. **View.** Sea, partial sea, city, garden, courtyard and the like. "No window" against any view is *different*. Two other views follow the two-word rule below.
3. **Kind of unit.** Room, studio, suite, apartment, villa, bed in a shared room; the number of bedrooms; private or shared bathroom.
4. **Grade.** Standard, superior, deluxe, club and the like, by the two-word rule below.
5. **Accessibility.** Made for disabled guests, or stated not to be.
6. **Smoking.** Smoking or non-smoking.

**The two-word rule**, for views and grades: two different words are *different* when either seller sells both, with this bed and kind of unit, at this hotel. Otherwise they are *not sure*, because a corner room can have two views and sellers rename grades. A seller that lists both sells them as two rooms, and that counts for more than a corner room that might fit both.

## Facts that can only separate

These are often left out or written loosely, so silence on one side is ignored. They can make a pair *different*, never *not sure*.

7. **Size.** Convert to square metres. Two sizes differ when the gap is more than a tenth of the larger one. For ranges, compare the two sizes that lie closest.
8. **Most guests.** Compare only a number stated as the most the room holds, or the words single, triple and quadruple. "Family", and a number that may be the number searched for, say nothing.

## The answer

*Different* if any fact is different. Otherwise *not sure* if any deciding fact is not sure, or if no bed, view or grade is promised by both. Otherwise *same*.

The answer is for two offers and does not carry over: 20 m² fits 22 m², and 22 m² fits 24 m², but 20 m² does not fit 24 m².

Board, cancellation, payment, tax and extras are terms, not the room. They are kept beside the answer and never change it.

| Seller A | Seller B | Answer | Why |
|---|---|---|---|
| Deluxe King Room | King Room, Deluxe | same | the same promise in another order |
| Deluxe Room, 1 king bed | Deluxe Room, 2 single beds | different | bed |
| Deluxe King | Deluxe King, city view | not sure | only B promises the view |
| Double Room | Double Room, private bathroom | not sure | A may have a shared one |
| Deluxe Double or Twin | Deluxe Twin | not sure | only B promises two beds |
| Standard Double | Deluxe Double; B also sells Standard Double | different | B sells both grades |
| Standard Double | Classic Double; neither sells both | not sure | grades may be renamed |
| Superior Twin | Accessible Superior Twin | not sure | only B promises it |
| Double, 20 m² | Double, 22.1 m² | same | the gap is under a tenth of 22.1 |
| Double Room, breakfast included | Double Room | same | breakfast is a term |

## When are two listings the same hotel?

When a booking on either is for the same property.

- **Same**: the address or position agrees, and the names differ only by a change of name, spelling, language or brand, with nothing that points to two houses.
- **Different**: two brands in one building; an annex with its own name and its own address, even when guests check in at the main house; flats in one building let by different managers.
- **Not sure**: the names fit, but one side gives neither address nor position, or what is given also fits two houses at one address.

## Scoring a matcher

`go run ./scripts/roomscore truth.csv answers.csv`

- `truth.csv` has the columns `pair,group,answer`; `answers.csv` has `pair,answer`. An answer is `same`, `different` or `unsure`.
- A group is one hotel. For hotel pairs, a group holds every pair that shares a property, so no property is in two groups.
- Pairs whose true answer is `unsure` are left out of the score and shown in the table, so that joins made there are visible.
- "Not sure" from the matcher counts as wrong.
- Accuracy is worked out per group and then averaged, so a hotel with many rooms counts once. Groups without a definite answer are not in it.
- The low end of the 95% range treats each group as one single observation, because pairs from one hotel are alike. It is the Chernoff-Hoeffding bound, which holds for any score between 0 and 1. With no mistakes at all it takes 72 groups to get above 95%.

The range holds only when the groups were drawn at random and independently, and only for hotels drawn the same way. Hotel pairs picked by the closest name are not: quote their accuracy without the range.
