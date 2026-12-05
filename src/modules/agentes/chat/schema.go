package chat

type ChatRequest struct {
	IDAgente   int64  `json:"id_agente" validate:"required,gt=0"`
	Mensaje    string `json:"mensaje"   validate:"required,min=1,max=2000"`
	IDSesion   string `json:"id_sesion" validate:"required,max=64"`
	UserID     int64  `json:"user_id"   validate:"omitempty"`
	EmpresaID  int64  `json:"empresa_id" validate:"omitempty"`
	SedeID     int64  `json:"sede_id"   validate:"omitempty"`
	TenantSlug string `json:"-"`
}

type ChatResponse struct {
	Respuesta string `json:"respuesta"`
}

// mensajeMeta es un mensaje dentro del aviso que envía Meta.
type mensajeMeta struct {
	From string `json:"from"`
	To   string `json:"to"`
	ID   string `json:"id"`
	Type string `json:"type"`
	Text struct {
		Body string `json:"body"`
	} `json:"text"`
	Location struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Name      string  `json:"name"`
		Address   string  `json:"address"`
	} `json:"location"`
	Image struct {
		ID       string `json:"id"`
		MimeType string `json:"mime_type"`
		Caption  string `json:"caption"`
	} `json:"image"`
	// código de usuario que Meta envía cuando oculta el número de la persona
	FromUserID string `json:"from_user_id"`
	ToUserID   string `json:"to_user_id"`
}

// avisoMeta es lo que Meta envía cuando pasa algo en un número.
type avisoMeta struct {
	Entry []struct {
		Changes []struct {
			Value struct {
				Metadata struct {
					IDTelefono string `json:"phone_number_id"`
				} `json:"metadata"`
				Messages      []mensajeMeta `json:"messages"`
				MessageEchoes []mensajeMeta `json:"message_echoes"`
				Statuses      []struct {
					ID     string `json:"id"`
					Status string `json:"status"`
				} `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// MensajeWhatsApp es un mensaje de WhatsApp ya leído del aviso de Meta.
type MensajeWhatsApp struct {
	IDTelefonoMeta string
	IDMensajeMeta  string
	Telefono       string
	Texto          string
	Ubicacion      map[string]interface{}
	IDImagen       string
}
