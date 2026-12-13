package domain

// maxMetaIDDigits acota el largo de un id de Meta (hoy tienen 13 a 17 dígitos).
const maxMetaIDDigits = 25

// ValidMetaID indica si id parece un id de Meta: sólo dígitos. Evita que un id
// con "/" o "?" arme otra ruta de la Graph API.
func ValidMetaID(id string) bool {
	if id == "" || len(id) > maxMetaIDDigits {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
