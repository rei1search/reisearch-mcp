package reisearch

// MultiFamilyPatch holds unit and building details. Pointers and lists accept
// null, which clears a stored value; update_property forwards the arguments as
// they were sent, because these types can't tell null from left out.
type MultiFamilyPatch struct {
	TotalUnits     *int              `json:"totalUnits,omitempty"`
	OccupiedUnits  *int              `json:"occupiedUnits,omitempty"`
	OfflineUnits   *int              `json:"offlineUnits,omitempty"`
	Buildings      *int              `json:"buildings,omitempty"`
	Stories        *int              `json:"stories,omitempty"`
	ParkingSpaces  *int              `json:"parkingSpaces,omitempty"`
	Laundry        *string           `json:"laundry,omitempty"`
	Elevator       *string           `json:"elevator,omitempty"`
	BuildingClass  *string           `json:"buildingClass,omitempty"`
	AdditionalApns []string          `json:"additionalApns,omitempty"`
	Utilities      *UnitUtilities    `json:"utilities,omitempty"`
	Units          []UnitPatch       `json:"units,omitempty"`
	UnitMix        []UnitLayoutPatch `json:"unitMix,omitempty"`
}

type UnitUtilities struct {
	Electric *UtilityPatch `json:"electric,omitempty"`
	Gas      *UtilityPatch `json:"gas,omitempty"`
	Water    *UtilityPatch `json:"water,omitempty"`
}

type UtilityPatch struct {
	Meter  *string `json:"meter,omitempty"`
	PaidBy *string `json:"paidBy,omitempty"`
}

type UnitPatch struct {
	ID          string   `json:"id"`
	Beds        *int     `json:"beds,omitempty"`
	Baths       *float64 `json:"baths,omitempty"`
	Sqft        *float64 `json:"sqft,omitempty"`
	Status      *string  `json:"status,omitempty"`
	CurrentRent *float64 `json:"currentRent,omitempty"`
	MarketRent  *float64 `json:"marketRent,omitempty"`
	Remove      bool     `json:"remove,omitempty"`
}

type UnitLayoutPatch struct {
	ID          string   `json:"id"`
	Beds        *int     `json:"beds,omitempty"`
	Baths       *float64 `json:"baths,omitempty"`
	Units       *int     `json:"units,omitempty"`
	AvgSqft     *float64 `json:"avgSqft,omitempty"`
	CurrentRent *float64 `json:"currentRent,omitempty"`
	MarketRent  *float64 `json:"marketRent,omitempty"`
	Remove      bool     `json:"remove,omitempty"`
}
