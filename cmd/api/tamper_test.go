package main

import "strings"

// tamperSignature cambia un carácter del MEDIO de la firma de un JWT. Alterar
// los últimos caracteres no sirve: el último carácter base64url lleva bits de
// relleno que el decodificador ignora, y con cierta probabilidad la firma
// decodificada queda idéntica (el token sigue siendo válido y la prueba falla
// de forma intermitente, sin que haya ninguna falsificación).
func tamperSignature(token string) string {
	i := strings.LastIndex(token, ".")
	sig := []byte(token[i+1:])
	mid := len(sig) / 2
	if sig[mid] == 'A' {
		sig[mid] = 'B'
	} else {
		sig[mid] = 'A'
	}
	return token[:i+1] + string(sig)
}
