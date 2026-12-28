//go:build darwin && arm64 && cgo

package inspection

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation
#include <CoreGraphics/CoreGraphics.h>
#include <string.h>

// Walk the parsed object graph, including stream dictionaries. Track
// references so Parent links and resource sharing cannot exhaust recursion.
typedef struct {
 const void *seen[2048];
 int count, depth, remaining, ok;
} Walk;
static void inspectObject(Walk *, CGPDFObjectRef);
static void inspectKey(const char *key, CGPDFObjectRef value, void *ctx) {
 Walk *w = ctx;
 if (!w->ok) return;
 const char *blocked[] = {"A","AA","OpenAction","JS","JavaScript","Launch","URI","EmbeddedFiles","EF","Filespec","F","AcroForm","XFA","Annots","OC","OCProperties","OCGs","Collection","RichMedia","Sound","Movie","UserUnit","PageMode","Encrypt","Prev","XRefStm","PresSteps","AF","Trans"};
 for (size_t i=0; i<sizeof(blocked)/sizeof(*blocked); i++) {
  if (!strcmp(key, blocked[i])) {w->ok=0; return;}
 }
 inspectObject(w,value);
}
static int enter(Walk *w, const void *ptr){
 if(!ptr || !w->ok || w->depth>=64 || w->count>=2048){w->ok=0;return 0;}
 for(int i=0;i<w->count;i++)if(w->seen[i]==ptr)return 0;
 w->seen[w->count++]=ptr;
 return 1;
}
static void inspectDictionary(Walk *w, CGPDFDictionaryRef d){
 if(!enter(w,d))return;
 w->depth++;
 CGPDFDictionaryApplyFunction(d,inspectKey,w);
 w->depth--;
}
static void inspectObject(Walk *w, CGPDFObjectRef o){
 if(!o || --w->remaining<0){w->ok=0;return;}
 CGPDFDictionaryRef d; CGPDFArrayRef a; CGPDFStreamRef s;const char *name;
 switch(CGPDFObjectGetType(o)){
 case kCGPDFObjectTypeDictionary:
  if(!CGPDFObjectGetValue(o,kCGPDFObjectTypeDictionary,&d)){w->ok=0;return;}
  inspectDictionary(w,d);break;
 case kCGPDFObjectTypeStream:
  if(!CGPDFObjectGetValue(o,kCGPDFObjectTypeStream,&s)){w->ok=0;return;}
  inspectDictionary(w,CGPDFStreamGetDictionary(s));break;
 case kCGPDFObjectTypeArray:
  if(!CGPDFObjectGetValue(o,kCGPDFObjectTypeArray,&a)){w->ok=0;return;}
  if(!enter(w,a))return;
  w->depth++;
  for(size_t i=0;w->ok && i<CGPDFArrayGetCount(a);i++){
   CGPDFObjectRef elem;
   if(!CGPDFArrayGetObject(a,i,&elem)){w->ok=0;break;}
   inspectObject(w,elem);
  }
  w->depth--; break;
 case kCGPDFObjectTypeName:
  if(!CGPDFObjectGetValue(o,kCGPDFObjectTypeName,&name) ||
    !strcmp(name,"JBIG2Decode") || !strcmp(name,"JPXDecode") || !strcmp(name,"Action") ||
    !strcmp(name,"EmbeddedFile") || !strcmp(name,"OCG") || !strcmp(name,"OCMD"))w->ok=0;
  break;
 default: break;
 }
}
static int validatePDF(const void *data,size_t len){
 CGDataProviderRef provider=CGDataProviderCreateWithData(NULL,data,len,NULL);
 if(!provider)return 0;
 CGPDFDocumentRef doc=CGPDFDocumentCreateWithProvider(provider);
 CGDataProviderRelease(provider);
 if(!doc)return 0;
 Walk walk={.remaining=50000,.ok=1};
 size_t n=CGPDFDocumentGetNumberOfPages(doc);
 if(CGPDFDocumentIsEncrypted(doc)||!n||n>5)walk.ok=0;
 if(walk.ok)inspectDictionary(&walk,CGPDFDocumentGetCatalog(doc));
 for(size_t i=1;walk.ok&&i<=n;i++){
  CGPDFPageRef page=CGPDFDocumentGetPage(doc,i);
  if(!page || CGPDFPageGetRotationAngle(page)!=0){walk.ok=0;break;}
  CGRect box=CGPDFPageGetBoxRect(page,kCGPDFMediaBox);
  if(!(box.size.width>0 && box.size.height>0 && box.size.width<=4096 && box.size.height<=4096 &&
       ceil(2*box.size.width)*ceil(2*box.size.height)<=4000000))walk.ok=0;
 }
 CGPDFDocumentRelease(doc);
 return walk.ok?(int)n:0;
}
*/
import "C"
import "unsafe"

func parsedPages(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	return int(C.validatePDF(unsafe.Pointer(&b[0]), C.size_t(len(b))))
}
