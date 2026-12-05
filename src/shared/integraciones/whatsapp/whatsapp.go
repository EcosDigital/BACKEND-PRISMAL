package whatsapp

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ecosistema/core/src/core"
)

const baseURL = "https://graph.facebook.com/v27.0/"

var clienteHTTP = &http.Client{Timeout: 20 * time.Second}

var negrillaMarkdown = regexp.MustCompile(`\*\*(.+?)\*\*`)

// EnviarTexto le manda un mensaje de texto a un cliente por WhatsApp, desde
// el número del negocio y devuelve el identificador del mensaje en Meta.
// Los errores nunca incluyen la llave.
func EnviarTexto(idTelefonoMeta, llave, telefonoCliente, texto string) (string, error) {

	// la IA escribe la negrilla con ** y WhatsApp usa un solo *
	texto = negrillaMarkdown.ReplaceAllString(texto, "*$1*")

	datos := map[string]interface{}{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"type":              "text",
		"text":              map[string]string{"body": texto},
	}
	ponerDestinatario(datos, telefonoCliente)

	return enviarMensaje(idTelefonoMeta, llave, datos)
}

// enviarMensaje envía un mensaje ya armado y devuelve su identificador en Meta.
func enviarMensaje(idTelefonoMeta, llave string, datos map[string]interface{}) (string, error) {

	var resp struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := llamarMeta(http.MethodPost, idTelefonoMeta+"/messages", llave, datos, &resp); err != nil {
		return "", err
	}
	if len(resp.Messages) == 0 {
		return "", nil
	}
	return resp.Messages[0].ID, nil
}

// SubirImagen le entrega a Meta una foto para enviarla después por su
// identificador, así sale de inmediato. Devuelve ese identificador.
func SubirImagen(idTelefonoMeta, llave string, datos []byte, mime string) (string, error) {

	var cuerpo bytes.Buffer
	w := multipart.NewWriter(&cuerpo)
	_ = w.WriteField("messaging_product", "whatsapp")
	_ = w.WriteField("type", mime)

	cabecera := textproto.MIMEHeader{}
	cabecera.Set("Content-Disposition", `form-data; name="file"; filename="foto.`+strings.TrimPrefix(mime, "image/")+`"`)
	cabecera.Set("Content-Type", mime)
	parte, err := w.CreatePart(cabecera)
	if err != nil {
		return "", err
	}
	if _, err := parte.Write(datos); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequest(http.MethodPost, baseURL+idTelefonoMeta+"/media", &cuerpo)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+llave)
	req.Header.Set("Content-Type", w.FormDataContentType())

	resp, err := clienteHTTP.Do(req)
	if err != nil {
		return "", errors.New("no se pudo subir la foto a Meta")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Meta rechazó la foto (código %d)%s", resp.StatusCode, motivoMeta(resp))
	}

	var respuesta struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&respuesta); err != nil || respuesta.ID == "" {
		return "", errors.New("Meta no devolvió el identificador de la foto")
	}
	return respuesta.ID, nil
}

// EnviarImagenSubida le manda al cliente una foto ya entregada a Meta, con un
// pie de foto. Devuelve el identificador del mensaje en Meta.
func EnviarImagenSubida(idTelefonoMeta, llave, telefonoCliente, idMedia, pie string) (string, error) {
	datos := map[string]interface{}{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"type":              "image",
		"image":             map[string]string{"id": idMedia, "caption": pie},
	}
	ponerDestinatario(datos, telefonoCliente)
	return enviarMensaje(idTelefonoMeta, llave, datos)
}

// DescargarImagen baja la foto que envió el cliente (máximo 5 MB)
func DescargarImagen(idMedia, llave string) ([]byte, string, error) {
	var info struct {
		URL      string `json:"url"`
		MimeType string `json:"mime_type"`
	}
	if err := llamarMeta(http.MethodGet, idMedia, llave, nil, &info); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequest(http.MethodGet, info.URL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+llave)
	resp, err := clienteHTTP.Do(req)
	if err != nil {
		return nil, "", errors.New("no se pudo descargar la imagen de Meta")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Meta rechazó la descarga de la imagen (código %d)", resp.StatusCode)
	}
	datos, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return nil, "", err
	}
	return datos, info.MimeType, nil
}

// ponerDestinatario indica a quién va el mensaje: los códigos de usuario de
// Meta llevan un punto (CO.123...); los teléfonos son solo dígitos.
func ponerDestinatario(datos map[string]interface{}, telefonoCliente string) {
	if strings.Contains(telefonoCliente, ".") {
		datos["recipient"] = telefonoCliente
	} else {
		datos["to"] = telefonoCliente
	}
}

// MarcarEscribiendo marca el mensaje del cliente como leído y le muestra
// "escribiendo…" mientras se prepara la respuesta.
func MarcarEscribiendo(idTelefonoMeta, llave, idMensaje string) error {
	return llamarMeta(http.MethodPost, idTelefonoMeta+"/messages", llave, map[string]interface{}{
		"messaging_product": "whatsapp",
		"status":            "read",
		"message_id":        idMensaje,
		"typing_indicator":  map[string]string{"type": "text"},
	}, nil)
}

// motivoMeta lee la explicación que Meta da cuando rechaza un pedido (no incluye la llave)
func motivoMeta(resp *http.Response) string {
	var datos struct {
		Error struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&datos); err != nil || datos.Error.Message == "" {
		return ""
	}
	return fmt.Sprintf(" %d: %s", datos.Error.Code, datos.Error.Message)
}

// ObtenerLlave cambia el código temporal que entrega la ventana de Meta por
// la llave con la que Prismar enviará mensajes por ese número.
func ObtenerLlave(codigo string) (string, error) {

	parametros := url.Values{}
	parametros.Set("client_id", core.Cfg.Meta_app_id)
	parametros.Set("client_secret", core.Cfg.Meta_app_secret)
	parametros.Set("code", codigo)

	resp, err := clienteHTTP.Get(baseURL + "oauth/access_token?" + parametros.Encode())
	if err != nil {
		// el error original trae la dirección completa, con el secreto
		return "", errors.New("no se pudo conectar con Meta")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("Meta rechazó la conexión (código %d)", resp.StatusCode)
	}

	var datos struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&datos); err != nil || datos.AccessToken == "" {
		return "", errors.New("Meta no entregó la llave")
	}

	return datos.AccessToken, nil
}

// llamarMeta hace un pedido a Meta. Los errores nunca incluyen la llave.
func llamarMeta(metodo, ruta, llave string, cuerpo map[string]interface{}, destino interface{}) error {

	var contenido bytes.Buffer
	if cuerpo != nil {
		if err := json.NewEncoder(&contenido).Encode(cuerpo); err != nil {
			return err
		}
	}

	req, err := http.NewRequest(metodo, baseURL+ruta, &contenido)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+llave)
	req.Header.Set("Content-Type", "application/json")

	resp, err := clienteHTTP.Do(req)
	if err != nil {
		return errors.New("no se pudo conectar con Meta")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("Meta rechazó el pedido (código %d)%s", resp.StatusCode, motivoMeta(resp))
	}

	if destino != nil {
		return json.NewDecoder(resp.Body).Decode(destino)
	}

	return nil
}

// ObtenerTelefono consulta qué número eligió el dueño en la ventana de Meta.
func ObtenerTelefono(idTelefonoMeta, llave string) (string, error) {

	var datos struct {
		Telefono string `json:"display_phone_number"`
	}

	err := llamarMeta(http.MethodGet, idTelefonoMeta+"?fields=display_phone_number", llave, nil, &datos)

	return datos.Telefono, err
}

// ObtenerNumeroDeCuenta busca el número de la cuenta de WhatsApp cuando Meta no lo envía.
func ObtenerNumeroDeCuenta(idCuentaMeta, llave string) (string, error) {
	var datos struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := llamarMeta(http.MethodGet, idCuentaMeta+"/phone_numbers?fields=id", llave, nil, &datos); err != nil {
		return "", err
	}
	if len(datos.Data) == 0 {
		return "", errors.New("la cuenta de WhatsApp no tiene números")
	}
	return datos.Data[0].ID, nil
}

// SincronizarApp copia contactos e historial de la app del celular; Meta exige hacerlo en 24 horas.
func SincronizarApp(idTelefonoMeta, llave string) error {
	for _, tipo := range []string{"smb_app_state_sync", "history"} {
		if err := llamarMeta(http.MethodPost, idTelefonoMeta+"/smb_app_data", llave, map[string]interface{}{
			"messaging_product": "whatsapp",
			"sync_type":         tipo,
		}, nil); err != nil {
			return err
		}
	}
	return nil
}

// SuscribirCuenta le pide a Meta que le avise a Prismar lo que pase en esa cuenta.
func SuscribirCuenta(idCuentaMeta, llave string) error {
	return llamarMeta(http.MethodPost, idCuentaMeta+"/subscribed_apps", llave, nil, nil)
}

// RegistrarNumero activa un número nuevo. No se usa si el número sigue
// funcionando en la app de WhatsApp Business del celular.
func RegistrarNumero(idTelefonoMeta, llave string) error {

	pin, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return errors.New("no se pudo generar el pin")
	}

	return llamarMeta(http.MethodPost, idTelefonoMeta+"/register", llave, map[string]interface{}{
		"messaging_product": "whatsapp",
		"pin":               fmt.Sprintf("%06d", pin.Int64()),
	}, nil)
}

// ConfigurarAvisos le indica a Meta a qué dirección avisar los mensajes de
// ese número. La dirección incluye el negocio al que pertenece.
func ConfigurarAvisos(idTelefonoMeta, llave, direccion string) error {
	return llamarMeta(http.MethodPost, idTelefonoMeta, llave, map[string]interface{}{
		"webhook_configuration": map[string]string{
			"override_callback_uri": direccion,
			"verify_token":          core.Cfg.Meta_verify_token,
		},
	}, nil)
}
