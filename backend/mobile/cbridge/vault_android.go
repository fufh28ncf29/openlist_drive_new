//go:build android && cgo && drive_cgo

package main

/*
#include <jni.h>
#include <stdlib.h>

// One process-lifetime provider. Never retain a thread-local JNIEnv.
typedef struct {
 JavaVM *vm;
 jobject object;
 jmethodID seal, open;
} vault;

static inline vault *bindVault(JNIEnv *env, jobject provider) {
 vault *v = calloc(1,sizeof(vault));
 if (!v) return NULL;
 jclass cls=(*env)->GetObjectClass(env,provider);
 if (!cls || (*env)->GetJavaVM(env,&v->vm)!=JNI_OK) goto fail;
 v->seal=(*env)->GetMethodID(env,cls,"seal","([B[B)[B");
 if (!v->seal) goto fail;
 v->open=(*env)->GetMethodID(env,cls,"open","([B[B)[B");
 if (!v->open) goto fail;
 v->object=(*env)->NewGlobalRef(env,provider);
 if (v->object) return v;
fail:
 if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
 free(v);
 return NULL;
}

static inline int invokeVault(vault *v, int seal, void *scope, int ns, void *in, int n, void *out, int capacity) {
 JNIEnv *env=NULL;
 int result=-1;
 int attached=0;
 jint state=(*v->vm)->GetEnv(v->vm,(void**)&env,JNI_VERSION_1_6);
 if (state==JNI_EDETACHED) {
   if ((*v->vm)->AttachCurrentThread(v->vm,&env,NULL)!=JNI_OK) return -1;
   attached=1;
 } else if (state!=JNI_OK) return -1;
 if ((*env)->PushLocalFrame(env,4)<0) goto done;
 jbyteArray key=(*env)->NewByteArray(env,ns);
 if (!key) goto pop;
 (*env)->SetByteArrayRegion(env,key,0,ns,scope);
 if ((*env)->ExceptionCheck(env)) goto pop;
 jbyteArray src=(*env)->NewByteArray(env,n);
 if (!src) goto pop;
 (*env)->SetByteArrayRegion(env,src,0,n,in);
 if ((*env)->ExceptionCheck(env)) goto pop;
 jbyteArray dst=(jbyteArray)(*env)->CallObjectMethod(env,v->object,seal?v->seal:v->open,key,src);
 if ((*env)->ExceptionCheck(env)||!dst) goto pop;
 jsize length=(*env)->GetArrayLength(env,dst);
 if (length<=capacity) {
    (*env)->GetByteArrayRegion(env,dst,0,length,out);
    if (!(*env)->ExceptionCheck(env)) result=length;
 }
pop:
 (*env)->PopLocalFrame(env,NULL);
done:
 if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
 if (attached) (*v->vm)->DetachCurrentThread(v->vm);
 return result;
}
*/
import "C"

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/fufh28ncf29/openlist_drive_new/backend/mobile/keyvault"
)

type androidVault struct{ ref *C.vault }

var vaultMu sync.Mutex
var installed bool

//export Java_drive_host_AndroidVault_bind
func Java_drive_host_AndroidVault_bind(env *C.JNIEnv, class C.jclass, provider C.jobject) C.jboolean {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if !installed {
		ref := C.bindVault(env, provider)
		if ref == nil {
			return 0
		}
		keyvault.Install(androidVault{ref})
		installed = true
	}
	return 1
}

func (v androidVault) call(seal C.int, scope string, input []byte) ([]byte, error) {
	if len(input) == 0 || len(scope) == 0 || len(input) > 8<<20 || len(scope) > 1<<20 {
		return nil, errors.New("invalid vault input")
	}
	// The scope contains NUL separators, so pass raw UTF-8 bytes instead of a C string.
	key := []byte(scope)
	out := make([]byte, len(input)+28)
	n := C.invokeVault(v.ref, seal, unsafe.Pointer(&key[0]), C.int(len(key)), unsafe.Pointer(&input[0]), C.int(len(input)), unsafe.Pointer(&out[0]), C.int(len(out)))
	if n < 0 {
		clear(out)
		return nil, errors.New("Android Keystore unavailable")
	}
	return out[:n], nil
}
func (v androidVault) Seal(scope string, cleartext []byte) ([]byte, error) {
	return v.call(1, scope, cleartext)
}
func (v androidVault) Open(scope string, ciphertext []byte) ([]byte, error) {
	return v.call(0, scope, ciphertext)
}
