// Package devices discovers peripherals and collects their reported battery state.
package devices

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const DefaultID = "aula-f87-default"

type Device struct {
	ID               string   `json:"id"`
	InstanceID       string   `json:"instance_id"`
	Model            string   `json:"model"`
	Manufacturer     string   `json:"manufacturer"`
	HardwareID       string   `json:"hardware_id"`
	Category         string   `json:"category"`
	Transport        string   `json:"transport"`
	Address          string   `json:"address,omitempty"`
	Description      string   `json:"description,omitempty"`
	ProductImage     string   `json:"product_image,omitempty"`
	ProductVariant   int      `json:"product_variant"`
	Wireless         bool     `json:"wireless"`
	BatterySupported bool     `json:"battery_supported"`
	Paths            []string `json:"paths,omitempty"`
	Connected        *bool    `json:"connected,omitempty"`
	Battery          *int     `json:"battery,omitempty"`
}

type Reading struct {
	Title         string               `json:"title"`
	Level         *int                 `json:"level"`
	Status        string               `json:"status"`
	Detail        string               `json:"detail"`
	Error         string               `json:"error"`
	Source        string               `json:"source"`
	Connected     *bool                `json:"connected"`
	Estimated     bool                 `json:"estimated"`
	Coarse        bool                 `json:"coarse"`
	ReportedModel string               `json:"reported_model,omitempty"`
	Extra         string               `json:"extra,omitempty"`
	VoltageMV     *int                 `json:"voltage_mv,omitempty"`
	Components    map[string]Component `json:"components,omitempty"`
}

type Component struct {
	Level    *int  `json:"level"`
	Charging *bool `json:"charging"`
}

func (r Reading) OK() bool {
	if r.Error != "" {
		return false
	}
	if r.Level != nil || r.Status == "充电中" {
		return true
	}
	for _, component := range r.Components {
		if component.Level != nil {
			return true
		}
	}
	return false
}

func (d Device) Label() string {
	if d.Manufacturer == "" || d.Manufacturer == "未提供" || strings.Contains(strings.ToLower(d.Model), strings.ToLower(d.Manufacturer)) {
		return d.Model
	}
	return d.Manufacturer + " " + d.Model
}

func Default() Device {
	return Device{
		ID: DefaultID, Model: "F87 Pro", Manufacturer: "AULA", HardwareID: "3554:FA09",
		Category: "键盘", Transport: "usb", Wireless: true, BatterySupported: true,
		ProductImage: "assets/aula-f87-pro-product.png",
	}
}

func Discovery(ctx context.Context, mode string) ([]Device, error) {
	switch mode {
	case "usb":
		return discoverUSB(ctx)
	case "bluetooth":
		return discoverBluetooth(ctx)
	default:
		return nil, fmt.Errorf("未知的设备搜索类型 %q", mode)
	}
}

func Read(ctx context.Context, d Device) Reading {
	if d.Transport == "bluetooth" {
		return readBluetooth(ctx, d)
	}
	return readUSB(ctx, d)
}

func stableID(instance string) string {
	hash := sha256.Sum256([]byte(strings.ToUpper(instance)))
	return fmt.Sprintf("%x", hash[:16])
}

func intPointer(n int) *int    { return &n }
func boolPointer(b bool) *bool { return &b }

type catalogModel struct {
	Key       string   `json:"key"`
	Name      string   `json:"model"`
	Aliases   []string `json:"aliases"`
	Signature string   `json:"identity_signature"`
	Support   string   `json:"battery_support"`
	Photos    []struct {
		Path     string   `json:"path"`
		Swatches []string `json:"swatches"`
	} `json:"photos"`
}

type Variant struct {
	Label  string   `json:"label"`
	Colors []string `json:"colors"`
}

var swatchPattern = regexp.MustCompile(`(?i)^#[0-9A-F]{6}$`)

func CatalogVariants(d Device) []Variant {
	model, ok := matchCatalog(d.Model)
	if !ok || (d.HardwareID == "3554:FA09" && model.Key == "f87pro") {
		return nil
	}
	variants := make([]Variant, 0, len(model.Photos))
	for i, photo := range model.Photos {
		entry := Variant{Label: fmt.Sprintf("配色 %d", i+1), Colors: make([]string, 0, len(photo.Swatches))}
		for _, color := range photo.Swatches {
			if swatchPattern.MatchString(color) {
				entry.Colors = append(entry.Colors, color)
			}
		}
		variants = append(variants, entry)
	}
	return variants
}

var products = struct {
	sync.RWMutex
	list []catalogModel
}{list: []catalogModel{
	{Key: "f87pro", Name: "F87 Pro", Aliases: []string{"F87 Pro"}, Signature: "03000000010b", Support: "compx"},
	{Key: "f75", Name: "F75", Aliases: []string{"F75"}, Signature: "0300000000cd", Support: "compx"},
	{Key: "f99-pro", Name: "F99 Pro", Aliases: []string{"F99 Pro"}, Signature: "030000000158", Support: "compx"},
	{Key: "f87s", Name: "F87S", Aliases: []string{"F87S"}, Support: "sonix-f87s"},
	{Key: "f87-prov2", Name: "F87 ProV2", Aliases: []string{"F87 ProV2"}, Support: "sonix-v2"},
}}

func LoadCatalog(root string) error {
	data, err := os.ReadFile(filepath.Join(root, "assets", "aula-catalog", "catalog.json"))
	if err != nil {
		return err
	}
	var catalog struct {
		Models []catalogModel `json:"models"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return err
	}
	if len(catalog.Models) == 0 {
		return errors.New("狼蛛型号目录为空")
	}
	products.Lock()
	products.list = catalog.Models
	products.Unlock()
	return nil
}

func CatalogModels() []string {
	products.RLock()
	defer products.RUnlock()
	names := make([]string, 0, len(products.list)+1)
	for _, model := range products.list {
		names = append(names, model.Name)
	}
	return append(names, "F87 Pro V2D")
}

func compactName(name string) string {
	var result strings.Builder
	for _, c := range strings.ToLower(name) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			result.WriteRune(c)
		}
	}
	return result.String()
}

func matchCatalog(name string) (catalogModel, bool) {
	name = strings.TrimPrefix(strings.TrimPrefix(compactName(name), "aula"), "langzhu")
	for {
		previous := name
		for _, suffix := range []string{"dongle", "receiver", "wirelesskeyboard", "gamingkeyboard", "keyboard", "24g", "80key", "8k"} {
			name = strings.TrimSuffix(name, suffix)
		}
		if name == previous {
			break
		}
	}
	products.RLock()
	defer products.RUnlock()
	for _, product := range products.list {
		if name == compactName(product.Name) {
			return product, true
		}
		for _, alias := range product.Aliases {
			if name == compactName(alias) {
				return product, true
			}
		}
	}
	return catalogModel{}, false
}

func catalogSignature(signature string) (catalogModel, bool) {
	products.RLock()
	defer products.RUnlock()
	for _, product := range products.list {
		if product.Signature == signature {
			return product, true
		}
	}
	return catalogModel{}, false
}

func SetModel(d Device, name string, variant int) (Device, error) {
	if variant < 0 || variant > 49 {
		return d, errors.New("无效的产品配色")
	}
	if compactName(name) == "f87prov2d" && strings.EqualFold(d.HardwareID, "0C45:FEFE") {
		d.Model, d.Manufacturer, d.Category = "F87 Pro V2D", "AULA", "键盘"
		d.ProductImage, d.Wireless, d.BatterySupported = "assets/aula-f87-pro-v2d-product.png", true, true
		d.ProductVariant = variant
		return d, nil
	}
	model, ok := matchCatalog(name)
	if !ok {
		return d, errors.New("未找到所选狼蛛型号")
	}
	d.Model, d.Manufacturer, d.Category, d.ProductVariant = model.Name, "AULA", "键盘", variant
	d.BatterySupported = model.Support == "compx" && d.HardwareID == "3554:FA09" ||
		model.Support == "sonix-f87s" && d.HardwareID == "0C45:FEF9" ||
		model.Support == "sonix-v2" && d.HardwareID == "0C45:FEFE"
	d.ProductImage = ""
	if len(model.Photos) > 0 {
		path := filepath.ToSlash(filepath.Clean(model.Photos[min(variant, len(model.Photos)-1)].Path))
		if strings.HasPrefix(path, "assets/aula-catalog/") {
			d.ProductImage = path
		}
	}
	return d, nil
}
