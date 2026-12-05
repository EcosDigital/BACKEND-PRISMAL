package chat

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ecosistema/core/src/modules/agentes/configuracion"
	"github.com/ecosistema/core/src/modules/agentes/orquestador"
	"github.com/ecosistema/core/src/shared/integraciones/gemini"
	"github.com/ecosistema/core/src/shared/integraciones/whatsapp"
	"github.com/ecosistema/core/src/shared/logging"
	"gorm.io/gorm"
)

// limiteHistorial es cuántos mensajes anteriores del chat se le envían
// al modelo como memoria de la conversación.
const limiteHistorial = 3

// limiteHistorialClientes es la memoria de los agentes que atienden clientes
// (sin "Encargado de"): tomar un pedido completo toma varios mensajes.
const limiteHistorialClientes = 10

// reglasClientes se agregan a los agentes que atienden clientes finales
// (sin "Encargado de"): no revelan inventario y saben tomar pedidos.
const reglasClientes = `

Nunca le digas al cliente cuántas unidades hay en inventario; di solo si está disponible o agotado.

Solo atiendes los temas del negocio que describen tus instrucciones. Si te piden otra cosa (por ejemplo tareas, textos o preguntas generales), responde con amabilidad que solo puedes ayudar con lo del negocio.

Tú atiendes a los clientes del negocio. Si te preguntan cómo usar el sistema Prismar (menús, pantallas, configuración), no lo expliques: di con amabilidad que tú te encargas de atender pedidos y que para eso está Eco, el asistente de Prismar.

Cuando el cliente confirme que quiere hacer un pedido:
1. Repítele los productos, cantidades y el total, y pide confirmación.
2. Pídele nombre, teléfono y dirección de entrega (y una referencia, opcional).
3. Usa registrar_pedido. Si responde con un motivo de error, explícaselo al cliente con amabilidad.
4. Si queda registrado, dale el número de pedido y dile que pronto lo contactarán.
Nunca digas que un pedido quedó registrado si registrar_pedido no lo confirmó.`

// datosAgente es lo que necesita un agente para responder, venga el mensaje
// de la pantalla de Prismar o de WhatsApp.
type datosAgente struct {
	ID            int
	Nombre        string
	Instrucciones string
	Modelo        string
	ParaClientes  bool
}

// canalWhatsApp es lo que algunas herramientas necesitan cuando el agente
// atiende por WhatsApp: la última foto del chat y dejar fotos listas para el cliente.
type canalWhatsApp struct {
	UltimaImagen func() (*gemini.Imagen, error)
	PrepararFoto func(datos []byte, mime, pie, codigo string) error
}

// fotoLista es una foto ya entregada a Meta, que sale justo después del texto.
type fotoLista struct {
	IDMedia string
	Pie     string
	Codigo  string
}

// intervaloEscribiendo renueva "escribiendo…": WhatsApp lo quita a los 25 segundos.
const intervaloEscribiendo = 20 * time.Second

// generarRespuesta arma la conversación y consulta a Gemini.
func generarRespuesta(db *gorm.DB, agente datosAgente, sedeID int64, tenantSlug string, chatID map[string]interface{}, mensaje string, imagen *gemini.Imagen, canal *canalWhatsApp) (string, error) {

	limite := limiteHistorial
	if agente.ParaClientes {
		limite = limiteHistorialClientes
	}

	historial, err := ListUltimosMensajes(db, chatID, limite)
	if err != nil {
		return "", err
	}

	nuevo := gemini.Mensaje{EsIA: false, Texto: mensaje}
	if imagen != nil {
		nuevo.Imagenes = []gemini.Imagen{*imagen}
	}
	conversacion := append(historial, nuevo)

	instrucciones := fmt.Sprintf("Te llamas %s.\n\n%s\n\n"+
		"Si te preguntan por datos del negocio (productos, precios, disponibilidad, etc.), usa la herramienta "+
		"consultar_encargado; nunca inventes esos datos.", agente.Nombre, agente.Instrucciones)

	// un agente sin "Encargado de" atiende a clientes finales: no revela
	// cantidades de inventario
	if agente.ParaClientes {
		instrucciones += reglasClientes
	}

	ctx := orquestador.Contexto{DB: db, SedeID: sedeID, TenantSlug: tenantSlug, Modelo: agente.Modelo, ImagenCliente: imagen}
	if canal != nil {
		ctx.UltimaImagen = canal.UltimaImagen
		ctx.PrepararFoto = canal.PrepararFoto
	}

	// el agente puede consultar a los encargados de módulo, pero no a sí mismo
	consultar, err := orquestador.HerramientaConsultarEncargado(ctx, agente.ID, nil, agente.ParaClientes)
	if err != nil {
		return "", err
	}

	herramientasAgente := []gemini.Herramienta{consultar}
	if agente.ParaClientes {
		herramientasAgente = append(herramientasAgente, orquestador.HerramientaRegistrarPedido(ctx, agente.Nombre))
	}

	// herramientas que el negocio activó para este agente
	activas, err := configuracion.ListHerramientasActivas(db, agente.ID)
	if err != nil {
		return "", err
	}
	for _, nombre := range activas {
		switch nombre {
		case "searchProducts":
			herramientasAgente = append(herramientasAgente, orquestador.HerramientaSearchProducts(ctx))
		case "compareWithCatalog":
			herramientasAgente = append(herramientasAgente, orquestador.HerramientaCompareWithCatalog(ctx))
		case "sendProductPhotos":
			herramientasAgente = append(herramientasAgente, orquestador.HerramientaSendProductPhotos(ctx))
		}
	}

	return gemini.GenerarConHerramientas(agente.Modelo, instrucciones, conversacion, herramientasAgente)

}

// EnviarMensaje recibe el mensaje de un usuario de Prismar que prueba el
// agente, arma la conversación (últimos mensajes + el nuevo), consulta a
// Gemini y guarda ambos mensajes.
func EnviarMensaje(db *gorm.DB, req *ChatRequest) (ChatResponse, error) {

	agentes, err := configuracion.FilterAgenteByID(db, req.IDAgente)
	if err != nil {
		return ChatResponse{}, err
	}

	if len(agentes) == 0 {
		return ChatResponse{}, errors.New("agente no encontrado")
	}

	agente := agentes[0]

	if !agente.IsActive {
		return ChatResponse{}, errors.New("el agente está apagado; enciéndelo en su configuración")
	}

	// identifica el chat: este agente con este usuario de Prismar, en esta
	// sesión de la pantalla (recargar o cambiar de agente empieza otra)
	chatID := map[string]interface{}{
		"id_agente":  agente.ID,
		"origen":     "prismar",
		"id_usuario": req.UserID,
		"id_sesion":  req.IDSesion,
	}

	respuesta, err := generarRespuesta(db, datosAgente{
		ID:            agente.ID,
		Nombre:        agente.Nombre,
		Instrucciones: agente.Instrucciones,
		Modelo:        agente.Modelo,
		ParaClientes:  agente.IDModuloRef == nil,
	}, req.SedeID, req.TenantSlug, chatID, req.Mensaje, nil, nil)
	if err != nil {
		return ChatResponse{}, err
	}

	if err := CreateMensaje(db, req.Mensaje, false, chatID, req.EmpresaID); err != nil {
		return ChatResponse{}, err
	}

	if err := CreateMensaje(db, respuesta, true, chatID, req.EmpresaID); err != nil {
		return ChatResponse{}, err
	}

	return ChatResponse{Respuesta: respuesta}, nil

}

// detalleChatWhatsApp identifica el chat de un agente con un cliente.
func detalleChatWhatsApp(idAgente int, telefono string) map[string]interface{} {
	return map[string]interface{}{"id_agente": idAgente, "origen": "whatsapp", "telefono": telefono}
}

// detalleMensajeWhatsApp agrega quién escribió y el identificador de Meta.
func detalleMensajeWhatsApp(chatID map[string]interface{}, autor, idMensajeMeta string) map[string]interface{} {
	detalle := map[string]interface{}{"autor": autor}
	for k, v := range chatID {
		detalle[k] = v
	}
	if idMensajeMeta != "" {
		detalle["id_mensaje_meta"] = idMensajeMeta
	}
	return detalle
}

// ProcesarLoteWhatsApp responde de una vez los mensajes que un cliente envió
// seguidos (texto, fotos, ubicación), salvo que el agente esté apagado o en
// pausa en ese chat.
func ProcesarLoteWhatsApp(db *gorm.DB, tenantSlug string, lote []MensajeWhatsApp) error {

	primero := lote[0]

	agentes, err := configuracion.FilterAgentePorTelefonoMeta(db, primero.IDTelefonoMeta)
	if err != nil {
		return err
	}
	if len(agentes) == 0 {
		return nil
	}
	agente := agentes[0]

	// Meta a veces avisa dos veces del mismo mensaje
	var nuevos []MensajeWhatsApp
	for _, m := range lote {
		repetido, err := ExistsMensajeMeta(db, m.IDMensajeMeta)
		if err != nil {
			return err
		}
		if !repetido {
			nuevos = append(nuevos, m)
		}
	}
	if len(nuevos) == 0 {
		return nil
	}

	chatID := detalleChatWhatsApp(agente.ID, primero.Telefono)

	guardarCliente := func() error {
		for _, m := range nuevos {
			detalle := detalleMensajeWhatsApp(chatID, "cliente", m.IDMensajeMeta)
			// la ubicación se guarda aparte para el futuro panel de emergencias
			if m.Ubicacion != nil {
				detalle["ubicacion"] = m.Ubicacion
			}
			if m.IDImagen != "" {
				detalle["imagen"] = map[string]interface{}{"id_media": m.IDImagen}
			}
			if err := CreateMensaje(db, m.Texto, false, detalle, agente.EmpresaID); err != nil {
				return err
			}
		}
		return nil
	}

	pausado, err := ExistsPausaDueno(db, agente.ID, primero.Telefono)
	if err != nil {
		return err
	}

	// si el agente no debe responder, igual se guarda lo que dijo el cliente
	if !agente.IsActive || pausado {
		return guardarCliente()
	}

	llave, err := whatsapp.DescifrarLlave(agente.LlaveCifrada)
	if err != nil {
		return err
	}

	// lo que el cliente escribió seguido se le pasa a la IA como un solo
	// mensaje; si envió fotos, la última se descarga para que la IA la vea
	textos := make([]string, 0, len(nuevos))
	var imagen *gemini.Imagen
	for _, m := range nuevos {
		texto := m.Texto
		if m.IDImagen != "" {
			datos, mime, err := whatsapp.DescargarImagen(m.IDImagen, llave)
			if err != nil {
				texto += " (no se pudo descargar la imagen)"
			} else {
				imagen = &gemini.Imagen{Datos: datos, MimeType: mime}
			}
		}
		textos = append(textos, texto)
	}

	var fotos []fotoLista
	canal := &canalWhatsApp{
		UltimaImagen: func() (*gemini.Imagen, error) {
			idMedia, err := UltimaImagenChat(db, chatID)
			if err != nil || idMedia == "" {
				return nil, err
			}
			datos, mime, err := whatsapp.DescargarImagen(idMedia, llave)
			if err != nil {
				return nil, err
			}
			return &gemini.Imagen{Datos: datos, MimeType: mime}, nil
		},
		PrepararFoto: func(datos []byte, mime, pie, codigo string) error {
			id, err := whatsapp.SubirImagen(primero.IDTelefonoMeta, llave, datos, mime)
			if err != nil {
				logging.Error.Printf("no se pudo preparar la foto %s: %v", codigo, err)
				return err
			}
			fotos = append(fotos, fotoLista{IDMedia: id, Pie: pie, Codigo: codigo})
			return nil
		},
	}

	// "escribiendo…" se renueva hasta que salgan el texto y las fotos
	ultimo := lote[len(lote)-1].IDMensajeMeta
	listo := make(chan struct{})
	defer close(listo)
	go func() {
		t := time.NewTicker(intervaloEscribiendo)
		defer t.Stop()
		for {
			select {
			case <-listo:
				return
			case <-t.C:
				_ = whatsapp.MarcarEscribiendo(primero.IDTelefonoMeta, llave, ultimo)
			}
		}
	}()

	respuesta, err := generarRespuesta(db, datosAgente{
		ID:            agente.ID,
		Nombre:        agente.Nombre,
		Instrucciones: agente.Instrucciones,
		Modelo:        agente.Modelo,
		ParaClientes:  true,
	}, agente.SedeID, tenantSlug, chatID, strings.Join(textos, "\n"), imagen, canal)
	if err != nil {
		return err
	}

	if err := guardarCliente(); err != nil {
		return err
	}

	// primero el texto y enseguida las fotos, cada una cuando Meta confirma la anterior
	idTexto, err := whatsapp.EnviarTexto(primero.IDTelefonoMeta, llave, primero.Telefono, respuesta)
	if err != nil {
		return err
	}
	esperarConfirmacion(idTexto, esperaConfirmacionFoto)

	var enviadas []string
	for _, f := range fotos {
		id, err := whatsapp.EnviarImagenSubida(primero.IDTelefonoMeta, llave, primero.Telefono, f.IDMedia, f.Pie)
		if err != nil {
			logging.Error.Printf("no se pudo enviar la foto %s: %v", f.Codigo, err)
			continue
		}
		enviadas = append(enviadas, fmt.Sprintf("%s (%s)", f.Pie, f.Codigo))
		esperarConfirmacion(id, esperaConfirmacionFoto)
	}

	// el agente recuerda qué fotos mostró, para entender "la 2" en el siguiente mensaje
	guardado := respuesta
	if len(enviadas) > 0 {
		guardado += "\n[Fotos enviadas: " + strings.Join(enviadas, "; ") + "]"
	}

	return CreateMensaje(db, guardado, true, detalleMensajeWhatsApp(chatID, "agente", ""), agente.EmpresaID)

}

// RegistrarMensajeDueno guarda lo que el dueño escribió desde su celular.
// Con eso el agente sabe qué se habló y se calla un rato en ese chat.
func RegistrarMensajeDueno(db *gorm.DB, msg MensajeWhatsApp) error {

	agentes, err := configuracion.FilterAgentePorTelefonoMeta(db, msg.IDTelefonoMeta)
	if err != nil {
		return err
	}
	if len(agentes) == 0 {
		return nil
	}
	agente := agentes[0]

	repetido, err := ExistsMensajeMeta(db, msg.IDMensajeMeta)
	if err != nil || repetido {
		return err
	}

	chatID := detalleChatWhatsApp(agente.ID, msg.Telefono)

	return CreateMensaje(db, msg.Texto, true, detalleMensajeWhatsApp(chatID, "dueno", msg.IDMensajeMeta), agente.EmpresaID)

}
