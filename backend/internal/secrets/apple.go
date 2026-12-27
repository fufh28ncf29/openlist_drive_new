//go:build darwin && cgo

package secrets

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
static int profileKey(const char *account, unsigned char *out) {
 CFStringRef name=CFStringCreateWithCString(NULL,account,kCFStringEncodingUTF8);
 if(!name)return 0;
 const void *keys[]={kSecClass,kSecAttrService,kSecAttrAccount,kSecReturnData};
 const void *values[]={kSecClassGenericPassword,CFSTR("OpenListDrive.local"),name,kCFBooleanTrue};
 CFDictionaryRef q=CFDictionaryCreate(NULL,keys,values,4,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
 CFTypeRef result=NULL;
 OSStatus st=SecItemCopyMatching(q,&result);
 CFRelease(q);
 int ok=0;
 if(st==errSecSuccess && result && CFGetTypeID(result)==CFDataGetTypeID() && CFDataGetLength((CFDataRef)result)==32){
 CFDataGetBytes((CFDataRef)result,CFRangeMake(0,32),out); ok=1;
 }else if(st==errSecItemNotFound && SecRandomCopyBytes(kSecRandomDefault,32,out)==errSecSuccess){
 CFDataRef data=CFDataCreate(NULL,out,32);
 const void *ak[]={kSecClass,kSecAttrService,kSecAttrAccount,kSecValueData,kSecAttrAccessible};
 const void *av[]={kSecClassGenericPassword,CFSTR("OpenListDrive.local"),name,data,kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly};
 CFDictionaryRef a=CFDictionaryCreate(NULL,ak,av,5,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
 ok=SecItemAdd(a,NULL)==errSecSuccess;
 CFRelease(a);CFRelease(data);
 }
 if(result)CFRelease(result);
 CFRelease(name);
 return ok;
}
*/
import "C"
import "unsafe"

func platformKey(dir, id string) []byte {
	name := C.CString(id)
	defer C.free(unsafe.Pointer(name))
	key := make([]byte, 32)
	if C.profileKey(name, (*C.uchar)(&key[0])) != 1 {
		return nil
	}
	return key
}
