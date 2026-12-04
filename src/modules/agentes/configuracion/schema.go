package configuracion

type AgenteRequest struct {
	Nombre        string `json:"nombre"        validate:"required,min=2,max=100"`
	Instrucciones string `json:"instrucciones" validate:"required,min=10"`
	Modelo        string `json:"modelo"        validate:"omitempty,max=100"`
	IsActive      *bool  `json:"is_active"     validate:"required"`
	IDModuloRef   *int64 `json:"id_modulo_ref" validate:"omitempty,gt=0"`
	UserID        int64  `json:"user_id"       validate:"omitempty"`
	EmpresaID     int64  `json:"empresa_id"    validate:"omitempty"`
	SedeID        int64  `json:"sede_id"       validate:"omitempty"`
}

type AgenteResponse struct {
	ID                int    `json:"id"`
	Nombre            string `json:"nombre"`
	Instrucciones     string `json:"instrucciones"`
	Modelo            string `json:"modelo"`
	IsActive          bool   `json:"is_active"`
	IDModuloRef       *int   `json:"id_modulo_ref"`
	Modulo            string `json:"modulo"`
	WhatsappTelefono  string `json:"whatsapp_telefono"`
	WhatsappConectado bool   `json:"whatsapp_conectado"`
}

type ModuloResponse struct {
	ID     int    `json:"id"`
	Nombre string `json:"nombre"`
}

// ConexionWhatsApp es lo que se guarda dentro de "details".
type ConexionWhatsApp struct {
	Telefono       string `json:"telefono"`
	IDTelefonoMeta string `json:"id_telefono_meta"`
	IDCuentaMeta   string `json:"id_cuenta_meta"`
	LlaveCifrada   string `json:"llave_cifrada"`
	Conectado      bool   `json:"conectado"`
}

// AgenteWhatsApp es el agente que atiende un número conectado.
type AgenteWhatsApp struct {
	ID            int
	Nombre        string
	Instrucciones string
	Modelo        string
	IsActive      bool
	EmpresaID     int64
	SedeID        int64
	LlaveCifrada  string
}

// ConectarWhatsAppRequest es lo que entrega la ventana de Meta al terminar.
type ConectarWhatsAppRequest struct {
	Codigo         string `json:"codigo"           validate:"required"`
	IDTelefonoMeta string `json:"id_telefono_meta" validate:"omitempty"`
	IDCuentaMeta   string `json:"id_cuenta_meta"   validate:"required"`
	Coexistencia   bool   `json:"coexistencia"`
	UserID         int64  `json:"user_id"          validate:"omitempty"`
	TenantSlug     string `json:"-"`
}
