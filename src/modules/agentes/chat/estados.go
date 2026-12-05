package chat

import (
	"sync"
	"time"
)

// esperaConfirmacionFoto es lo máximo que se espera a que Meta confirme que
// una foto salió antes de enviar la siguiente (para que lleguen en orden).
const esperaConfirmacionFoto = 3 * time.Second

var (
	estadosMu   sync.Mutex
	esperas     = map[string]chan struct{}{}
	confirmados = map[string]time.Time{}
)

// esperarConfirmacion espera a que Meta confirme que el mensaje salió, hasta
// un máximo de tiempo.
func esperarConfirmacion(idMensaje string, maximo time.Duration) {

	if idMensaje == "" {
		return
	}

	estadosMu.Lock()
	if _, ok := confirmados[idMensaje]; ok {
		delete(confirmados, idMensaje)
		estadosMu.Unlock()
		return
	}
	ch := make(chan struct{})
	esperas[idMensaje] = ch
	estadosMu.Unlock()

	select {
	case <-ch:
	case <-time.After(maximo):
	}

	estadosMu.Lock()
	delete(esperas, idMensaje)
	estadosMu.Unlock()
}

// avisarConfirmacion la llama el aviso de Meta cuando un mensaje enviado salió.
func avisarConfirmacion(idMensaje string) {

	estadosMu.Lock()
	defer estadosMu.Unlock()

	if ch, ok := esperas[idMensaje]; ok {
		close(ch)
		delete(esperas, idMensaje)
		return
	}

	// la confirmación llegó antes de que alguien la esperara: se recuerda un momento
	confirmados[idMensaje] = time.Now()
	for id, t := range confirmados {
		if time.Since(t) > time.Minute {
			delete(confirmados, id)
		}
	}
}
