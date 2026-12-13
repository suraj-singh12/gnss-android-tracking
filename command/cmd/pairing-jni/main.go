//go:build cgo && pairingjni

// Command pairing-jni is the Android adapter for the shared pairing core.
package main

/*
#include <jni.h>

static inline jsize pair_len(JNIEnv *env, jbyteArray array) {
	return array ? (*env)->GetArrayLength(env, array) : 0;
}
static inline void pair_read(JNIEnv *env, jbyteArray array, jsize n, jbyte *data) {
	(*env)->GetByteArrayRegion(env, array, 0, n, data);
}
static inline jbyteArray pair_write(JNIEnv *env, jsize n, const jbyte *data) {
	jbyteArray array = (*env)->NewByteArray(env, n);
	if (array && n) (*env)->SetByteArrayRegion(env, array, 0, n, data);
	return array;
}
*/
import "C"

import (
	"encoding/binary"
	"sync"
	"unsafe"

	"github.com/suraj-singh12/gnss-android-tracking/command/internal/pairing"
)

var clientState struct {
	sync.Mutex
	generation uint64
	client     *pairing.Client
}

func input(env *C.JNIEnv, value C.jbyteArray) []byte {
	n := int(C.pair_len(env, value))
	if n <= 0 || n > 4096 {
		return nil
	}
	result := make([]byte, n)
	C.pair_read(env, value, C.jsize(n), (*C.jbyte)(unsafe.Pointer(&result[0])))
	return result
}

func output(env *C.JNIEnv, value []byte) C.jbyteArray {
	if len(value) == 0 {
		return 0
	}
	return C.pair_write(env, C.jsize(len(value)), (*C.jbyte)(unsafe.Pointer(&value[0])))
}

//export Java_org_gnss_tracking_PairingNative_begin
func Java_org_gnss_tracking_PairingNative_begin(env *C.JNIEnv, _ C.jobject, authority, session, code C.jbyteArray) C.jbyteArray {
	clientState.Lock()
	defer clientState.Unlock()
	if clientState.client != nil {
		clientState.client.Clear()
		clientState.client = nil
	}
	password := input(env, code)
	defer clear(password)
	c, ke1, err := pairing.Start(string(input(env, authority)), string(input(env, session)), string(password))
	if err != nil {
		return 0
	}
	clientState.client = c
	clientState.generation++
	return output(env, append(binary.BigEndian.AppendUint64(nil, clientState.generation), ke1...))
}

//export Java_org_gnss_tracking_PairingNative_finish
func Java_org_gnss_tracking_PairingNative_finish(env *C.JNIEnv, _ C.jobject, generation C.jlong, response C.jbyteArray) C.jbyteArray {
	clientState.Lock()
	defer clientState.Unlock()
	if clientState.client == nil || uint64(generation) != clientState.generation {
		return 0
	}
	c := clientState.client
	clientState.client = nil
	ke3, key, err := c.Finish(input(env, response))
	defer clear(key)
	if err != nil {
		return 0
	}
	result := append(ke3, key...)
	defer clear(result)
	return output(env, result)
}

//export Java_org_gnss_tracking_PairingNative_abort
func Java_org_gnss_tracking_PairingNative_abort(env *C.JNIEnv, _ C.jobject, generation C.jlong) {
	clientState.Lock()
	defer clientState.Unlock()
	if clientState.client != nil && uint64(generation) == clientState.generation {
		clientState.client.Clear()
		clientState.client = nil
	}
}

//export Java_org_gnss_tracking_PairingNative_crypt
func Java_org_gnss_tracking_PairingNative_crypt(env *C.JNIEnv, _ C.jobject, seal C.jboolean, key, authority, session, device, generation, label, data C.jbyteArray) C.jbyteArray {
	secret := input(env, key)
	defer clear(secret)
	payload := input(env, data)
	defer clear(payload)
	var result []byte
	var err error
	action := pairing.Open
	if seal != 0 {
		action = pairing.Seal
	}
	result, err = action(secret, string(input(env, authority)), string(input(env, session)), string(input(env, device)),
		string(input(env, generation)), string(input(env, label)), payload)
	defer clear(result)
	if err != nil {
		return 0
	}
	return output(env, result)
}

func main() {}
