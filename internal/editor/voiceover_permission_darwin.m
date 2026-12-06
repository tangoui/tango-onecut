#import <AVFoundation/AVFoundation.h>
#import <Foundation/Foundation.h>

int yijian_microphone_status(void) {
    @autoreleasepool {
        NSString *usage = [[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"];
        if (![usage isKindOfClass:[NSString class]] || usage.length == 0) return -1;
        return (int)[AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
    }
}

void yijian_request_microphone(void) {
    [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) {
        (void)granted;
    }];
}
