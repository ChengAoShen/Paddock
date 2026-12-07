package main

import (
	"errors"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// captureScaled takes the page as WebKit renders it at scale times its
// size (a fresh rendering, not an enlarged copy), so design reviews get
// @2x images on a 1x display. width is the page's width in points.
func captureScaled(win *mygo.Window, width, scale int, cb func([]byte, error)) {
	mygo.RunOnMain(func() {
		web := findWebView(objc.ID(win.NativeHandle()).Send(objc.RegisterName("contentView")))
		if web == 0 {
			cb(nil, errors.New("shot: no web view"))
			return
		}
		cfg := objc.ID(objc.GetClass("WKSnapshotConfiguration")).Send(objc.RegisterName("new"))
		num := objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithInt:"), int32(width*scale))
		cfg.Send(objc.RegisterName("setSnapshotWidth:"), num)
		var blk objc.Block
		blk = objc.NewBlock(func(_ objc.Block, img objc.ID, err objc.ID) {
			defer blk.Release()
			defer cfg.Send(objc.RegisterName("release"))
			if err != 0 || img == 0 {
				cb(nil, errors.New("shot: snapshot failed"))
				return
			}
			cb(pngOf(img), nil)
		})
		web.Send(objc.RegisterName("takeSnapshotWithConfiguration:completionHandler:"), cfg, blk)
	})
}

func findWebView(v objc.ID) objc.ID {
	if v == 0 {
		return 0
	}
	if objc.Send[bool](v, objc.RegisterName("isKindOfClass:"), objc.ID(objc.GetClass("WKWebView"))) {
		return v
	}
	subs := v.Send(objc.RegisterName("subviews"))
	n := objc.Send[uint](subs, objc.RegisterName("count"))
	for i := uint(0); i < n; i++ {
		if w := findWebView(subs.Send(objc.RegisterName("objectAtIndex:"), i)); w != 0 {
			return w
		}
	}
	return 0
}

func pngOf(img objc.ID) []byte {
	tiff := img.Send(objc.RegisterName("TIFFRepresentation"))
	rep := objc.ID(objc.GetClass("NSBitmapImageRep")).Send(objc.RegisterName("imageRepWithData:"), tiff)
	if rep == 0 {
		return nil
	}
	dict := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionary"))
	data := rep.Send(objc.RegisterName("representationUsingType:properties:"), uint(4), dict)
	n := objc.Send[uint](data, objc.RegisterName("length"))
	p := objc.Send[unsafe.Pointer](data, objc.RegisterName("bytes"))
	return append([]byte(nil), unsafe.Slice((*byte)(p), n)...)
}
