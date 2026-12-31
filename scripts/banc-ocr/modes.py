"""Deux conversions supplémentaires dans l'espace temporaire du banc."""
import json
import subprocess as sp
import threading
import time

REPLY_TIMEOUT = 90


def read_reply(process):
    expired = threading.Event()

    def interrupt():
        expired.set()
        process.kill()

    timer = threading.Timer(REPLY_TIMEOUT, interrupt)
    timer.start()
    try:
        line = process.stdout.readline()
    finally:
        timer.cancel()
        timer.join()
    if expired.is_set():
        raise TimeoutError("Le serveur MCP ne répond pas.")
    return json.loads(line)


def finish(process, timeout):
    try:
        return process.communicate(timeout=timeout)[0]
    except BaseException:
        process.kill()
        process.wait()
        raise
    finally:
        if process.stdin:
            process.stdin.close()
        process.stdout.close()


def check_modes(root, exe, sample, extract):
    mcp = sp.Popen([exe, 'mcp', '--root', root], stdin=sp.PIPE, stdout=sp.PIPE)

    def send(method, params, number=None):
        request = dict(jsonrpc='2.0', method=method, params=params)
        if number is not None:
            request['id'] = number
        mcp.stdin.write(json.dumps(request).encode() + b'\n')
        mcp.stdin.flush()
        if number is not None:
            response = read_reply(mcp)
            assert response['id'] == number and 'result' in response
            return response['result']

    try:
        send('initialize', dict(protocolVersion='2025-06-18', capabilities={},
                                clientInfo=dict(name='banc', version='1')), 1)
        send('notifications/initialized', {})
        args = dict(files=[str(sample)], out=str(root/'mcp'), ocr=True)
        result = send('tools/call', dict(name='convert_files', arguments=args), 2)
        assert not result.get('isError')
        made = result['structuredContent']['made']
        assert len(made) == 1 and made[0]['ocr']['read'] == 1
        assert 'Dossier 4512' in extract(made[0]['pdf'])
        print('MCP : Dossier 4512, une page lue.', flush=True)
    finally:
        finish(mcp, 10)

    inbox = root/'entree'
    inbox.mkdir()
    sample.rename(inbox/sample.name)
    pdf = root/'sortie'/(sample.stem+'.pdf')
    done = root/'traites'
    watch = sp.Popen([exe, '--watch', '--ocr', '--in', inbox, '--out', pdf.parent,
                      '--done', done, '--errors', root/'erreurs', '--settle', '0',
                      '--every', '5'], stdout=sp.PIPE)
    try:
        for _ in range(120):
            if (done/sample.name).exists() or watch.poll() is not None:
                break
            time.sleep(.25)
    finally:
        try:
            if watch.poll() is None:
                sp.run([exe, '--stop', '--in', inbox], stdout=sp.PIPE, timeout=10, check=True)
        finally:
            log = finish(watch, 20)
    assert watch.returncode == 0 and b'Pages lues : 1' in log, log
    assert (done/sample.name).exists() and 'Dossier 4512' in extract(pdf)
    print('Surveillance : Dossier 4512, une page lue, original rangé.')
