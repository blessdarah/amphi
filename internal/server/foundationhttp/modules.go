package foundationhttp

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"unisys/internal/foundation/module"
	"unisys/internal/platform/i18n"
)

// ---------- wire types ----------

type InstitutionModule struct {
	Code     string   `json:"code" example:"M17"`
	Name     string   `json:"name" doc:"In the caller's language"`
	Group    string   `json:"group" enum:"foundation,student_lifecycle,teaching,assessment,finance,campus_life,people_operations"`
	Core     bool     `json:"core" doc:"Always on; can't be switched off"`
	Licensed bool     `json:"licensed" doc:"Bought by the institution. Only a licensed module can be switched on"`
	Enabled  bool     `json:"enabled" doc:"Switched on: its screens and endpoints work"`
	Needs    []string `json:"needs" doc:"Modules that must be on for this one to work"`
}

type ModulesOutput struct {
	Body struct {
		Items []InstitutionModule `json:"items"`
	}
}

type SwitchModuleInput struct {
	Code string `path:"code" pattern:"^M[0-9]{2}$" example:"M17"`
	Body struct {
		Enabled bool   `json:"enabled"`
		Reason  string `json:"reason,omitempty" maxLength:"500" doc:"Kept in the audit log"`
	}
}

type ModuleOutput struct{ Body InstitutionModule }

// ---------- operations ----------

// RegisterModules adds the institution's modules (M30, A-01 step 4) to api.
func RegisterModules(api huma.API, svc *module.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "listInstitutionModules", Method: http.MethodGet, Path: "/v1/institution/modules", Tags: []string{tagModules},
		Summary: "The module catalogue as this institution has it (anyone signed in)",
		Description: "Every module of the catalogue, in its order, with whether the institution bought it (`licensed`) and " +
			"switched it on (`enabled`). The console shows only enabled modules. Licences are set by us at provisioning.",
		Errors: []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*ModulesOutput, error) {
		ms, err := svc.List(ctx)
		if err != nil {
			return nil, err
		}
		locale := i18n.LocaleFrom(ctx)
		o := &ModulesOutput{}
		o.Body.Items = make([]InstitutionModule, 0, len(ms))
		for _, m := range ms {
			o.Body.Items = append(o.Body.Items, toModule(locale, m))
		}
		return o, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "switchInstitutionModule", Method: http.MethodPut, Path: "/v1/institution/modules/{code}", Tags: []string{tagModules},
		Summary: "Switch a module on or off (system administrator)",
		Description: "Only a licensed module can be switched on (`module.not_licensed`), and only when the modules it needs " +
			"are on (`module.needs`). A module can't be switched off while another that needs it is on " +
			"(`module.needed_by`), and core modules never (`module.core`). Switching off hides the module: its endpoints " +
			"answer 403 `module.disabled`, and its data is kept for when it is switched on again. Setting the state it " +
			"already has changes nothing. Other API instances apply a switch within 60 seconds.",
		Errors: manageErrors,
	}, func(ctx context.Context, in *SwitchModuleInput) (*ModuleOutput, error) {
		m, err := svc.Switch(ctx, in.Code, in.Body.Enabled, in.Body.Reason)
		if err != nil {
			return nil, err
		}
		return &ModuleOutput{Body: toModule(i18n.LocaleFrom(ctx), m)}, nil
	})
}

func toModule(locale string, m module.Setting) InstitutionModule {
	needs := m.Needs
	if needs == nil {
		needs = []string{}
	}
	return InstitutionModule{Code: m.Code, Name: m.Name(locale), Group: m.Group, Core: m.Core, Licensed: m.Licensed,
		Enabled: m.On(), Needs: needs}
}
