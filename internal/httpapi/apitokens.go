package httpapi

import (
	"net/http"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/vehicles"
)

// apiTokenJSON describes one of the caller's scoped API tokens without its raw secret.
type apiTokenJSON struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Prefix      string   `json:"prefix"`
	Scopes      []string `json:"scopes"`
	AllVehicles bool     `json:"all_vehicles"`
	VehicleIDs  []int64  `json:"vehicle_ids"`
	ExpiresAt   *string  `json:"expires_at"`
	CreatedAt   string   `json:"created_at"`
	LastUsedAt  *string  `json:"last_used_at"`
	LastUsedIP  string   `json:"last_used_ip"`
}

func apiTokenToJSON(t auth.APIToken) apiTokenJSON {
	scopes := make([]string, len(t.Scopes))
	for i, s := range t.Scopes {
		scopes[i] = string(s)
	}
	vids := t.VehicleIDs
	if vids == nil {
		vids = []int64{}
	}
	return apiTokenJSON{
		ID:          t.ID,
		Name:        t.Name,
		Prefix:      t.Prefix,
		Scopes:      scopes,
		AllVehicles: t.AllVehicles,
		VehicleIDs:  vids,
		ExpiresAt:   nonEmptyStrPtr(t.ExpiresAt),
		CreatedAt:   t.CreatedAt,
		LastUsedAt:  nonEmptyStrPtr(t.LastUsedAt),
		LastUsedIP:  t.LastUsedIP,
	}
}

func nonEmptyStrPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Server) listAPITokens(w http.ResponseWriter, r *http.Request) error {
	list, err := s.apiTokens.List(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	items := make([]apiTokenJSON, len(list))
	for i, t := range list {
		items[i] = apiTokenToJSON(t)
	}
	writeJSON(w, http.StatusOK, newList(items, int64(len(items))))
	return nil
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name        string   `json:"name"`
		Scopes      []string `json:"scopes"`
		AllVehicles *bool    `json:"all_vehicles"`
		VehicleIDs  []int64  `json:"vehicle_ids"`
		ExpiresAt   string   `json:"expires_at"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		return err
	}
	allVehicles := true
	if req.AllVehicles != nil {
		allVehicles = *req.AllVehicles
	}
	scopes := make([]auth.TokenScope, len(req.Scopes))
	for i, sc := range req.Scopes {
		scopes[i] = auth.TokenScope(sc)
	}
	u := currentUser(r)
	var seesVehicle func(int64) bool
	if !allVehicles && len(req.VehicleIDs) > 0 {
		// Check both vehicle visibility and existence so tokens cannot bind to missing IDs.
		rows, err := s.vehicles.List(r.Context(), vehicles.All, visibleVehicles(r))
		if err != nil {
			return err
		}
		visible := make(map[int64]bool, len(rows))
		for _, v := range rows {
			visible[v.ID] = true
		}
		seesVehicle = func(id int64) bool {
			return u.Access.Sees(id) && visible[id]
		}
	}
	tok, raw, err := s.apiTokens.Create(r.Context(), u.ID, auth.CreateAPITokenInput{
		Name:        req.Name,
		Scopes:      scopes,
		AllVehicles: allVehicles,
		VehicleIDs:  req.VehicleIDs,
		ExpiresAt:   req.ExpiresAt,
	}, seesVehicle)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_token": apiTokenToJSON(tok),
		"token":     raw,
	})
	return nil
}

func (s *Server) revokeAPIToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.apiTokens.RevokeOwn(r.Context(), currentUser(r).ID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
