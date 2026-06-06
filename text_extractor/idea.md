i would like to create text_extractor service so this service would do Speech-to-text that's using python that use lib faster_whisper import WhisperModel

so currently am using macos apple M1

so about this service would be is
1. this service would receive request to translate from restapi
so the input would have is filepath, idempotencyKey, language, callbackURL
this is example payload
{
    "filepath":"/abc/xxx/example.mp4",
    "idempotencyKey":"xxxasbbfbfsfxx",
    "language":"tha",
    "callbackURL":"http://abcddxxx/receive?workflowid=dfkskdovdpog",
}

so about the output when this service was done it should response like this

{
    "status":"success"
    "description":"text to speech done"
    "result":[
                {
                    "text":"สวัสดีครับ ผมชื่อ เจ็ม มาจากประเทศไทย",
                    "start":1020,
                    "end":5211,
                },
                {
                    "text":"วันนี้ จะพามาดู หนูน้อย",
                    "start":9002,
                    "end":12211,
                },
            ]
    "timestamp":17229929 (unix timestamp as milliseconds),
    "idempotency_key":"ffskdfiodsfoin"
}

text is the text result of speech-to-text
start is the time as millisecond that's start the text
end is the time as millisecond that's end the text

or if it's process failed, it's would notify back too
-----

so the callbackURL is when this process is done so just send result to following the callbackURL

note. this service that's able to do as asynchronous and able to define the number of concurrent that this service would able to do

so it's able to do asynchronous by just receive and able to response by use callbackurl, So about number of concurrent is this service need to able to config that to prevent too much doing over.So i would like you to suggest the solution how can we control the concurrent for this service