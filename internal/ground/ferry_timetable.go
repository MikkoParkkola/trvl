package ground

import "github.com/MikkoParkkola/trvl/internal/models"

// dropBuiltInTimetable leaves out a ferry line's built-in timetable when a live
// source gave its sailings, and with it the note that explains those fares.
func dropBuiltInTimetable(routes []models.GroundRoute, statuses []models.ProviderStatus) []models.GroundRoute {
	kept, dropped := models.DropSupersededFerryEstimates(routes)
	for _, r := range kept {
		delete(dropped, r.Provider) // still shows rows of its own: its note stays
	}
	for i := range statuses {
		if dropped[statuses[i].ID] && statuses[i].Status == models.StatusOK {
			statuses[i].FixHint = ""
		}
	}
	return kept
}
