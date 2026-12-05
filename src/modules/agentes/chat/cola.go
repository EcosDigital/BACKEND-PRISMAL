package chat

import (
	"sync"
	"time"

	"github.com/ecosistema/core/src/modules/agentes/configuracion"
	"github.com/ecosistema/core/src/shared/integraciones/whatsapp"
	"github.com/ecosistema/core/src/shared/logging"
	"gorm.io/gorm"
)

// esperaAgrupar es cuánto se espera a que el cliente termine de escribir
// antes de responder todo junto (por ejemplo, una foto y dos mensajes).
const esperaAgrupar = 3 * time.Second

// colaChat guarda los mensajes de un chat que esperan respuesta. Su candado
// hace que los lotes de un mismo chat se atiendan de uno en uno y en orden.
type colaChat struct {
	atendiendo   sync.Mutex
	pendientes   []MensajeWhatsApp
	temporizador *time.Timer
}

var (
	colasMu sync.Mutex
	colas   = map[string]*colaChat{}
)

// EncolarMensajeWhatsApp pone el mensaje del cliente en espera y programa la
// respuesta: si llegan más mensajes en pocos segundos, se responden juntos.
func EncolarMensajeWhatsApp(db *gorm.DB, tenant string, msg MensajeWhatsApp) {

	clave := tenant + "|" + msg.IDTelefonoMeta + "|" + msg.Telefono

	// el cliente ve "escribiendo…" mientras se espera y se prepara la respuesta
	go mostrarEscribiendo(db, msg)

	colasMu.Lock()
	defer colasMu.Unlock()

	c, ok := colas[clave]
	if !ok {
		c = &colaChat{}
		colas[clave] = c
	}

	// Meta a veces avisa dos veces del mismo mensaje
	for _, p := range c.pendientes {
		if p.IDMensajeMeta == msg.IDMensajeMeta {
			return
		}
	}

	c.pendientes = append(c.pendientes, msg)

	if c.temporizador != nil {
		c.temporizador.Stop()
	}
	c.temporizador = time.AfterFunc(esperaAgrupar, func() { atenderCola(db, tenant, clave, c) })
}

// mostrarEscribiendo marca el mensaje como leído y le muestra "escribiendo…"
// al cliente, salvo que el agente esté apagado o el dueño esté atendiendo.
func mostrarEscribiendo(db *gorm.DB, msg MensajeWhatsApp) {

	agentes, err := configuracion.FilterAgentePorTelefonoMeta(db, msg.IDTelefonoMeta)
	if err != nil || len(agentes) == 0 || !agentes[0].IsActive {
		return
	}

	pausado, err := ExistsPausaDueno(db, agentes[0].ID, msg.Telefono)
	if err != nil || pausado {
		return
	}

	llave, err := whatsapp.DescifrarLlave(agentes[0].LlaveCifrada)
	if err != nil {
		return
	}

	if err := whatsapp.MarcarEscribiendo(msg.IDTelefonoMeta, llave, msg.IDMensajeMeta); err != nil {
		logging.Error.Printf("no se pudo mostrar 'escribiendo' en WhatsApp: %v", err)
	}
}

// atenderCola responde los mensajes que esperan en un chat.
func atenderCola(db *gorm.DB, tenant, clave string, c *colaChat) {

	c.atendiendo.Lock()
	defer c.atendiendo.Unlock()

	colasMu.Lock()
	lote := c.pendientes
	c.pendientes = nil
	colasMu.Unlock()

	if len(lote) > 0 {
		if err := ProcesarLoteWhatsApp(db, tenant, lote); err != nil {
			logging.Error.Printf("error atendiendo mensaje de WhatsApp: %v", err)
		}
	}

	// si no llegó nada nuevo mientras se respondía, el chat sale de la memoria
	colasMu.Lock()
	if len(c.pendientes) == 0 && colas[clave] == c {
		delete(colas, clave)
	}
	colasMu.Unlock()
}
