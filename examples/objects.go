package examples

import "github.com/icey-sam/servesoft/v2/utility"

type User struct {
	Id           int64
	FirstName    string
	OtherNames   string
	Role         string `json:"role,omitempty"`
	Otp          string `json:"otp,omitempty"`
	IsEnabled2FA bool   `json:"Is_enabled_2fa,omitempty"`
}

func (f *User) validate() error {
	return utility.Validate(f)
}

type Food struct {
	Name string `json:"name"`
}

func (f *Food) validate() error {
	return utility.Validate(f)
}

type Car struct {
	Id             int64
	Brand          string
	Model          string
	Year           int64
	ManufacturerId int64 `json:"manufacturer_id,omitempty" fk:"manufacturer(id) ON DELETE CASCADE"`
}

type Users struct {
	Id           int64
	FirstName    string
	OtherNames   string
	Role         string `json:"role,omitempty"`
	Otp          string `json:"otp,omitempty"`
	IsEnabled2FA bool   `json:"Is_enabled_2fa,omitempty"`
}

type Manufacturer struct {
	Id      int64
	Name    string
	Address string
}
